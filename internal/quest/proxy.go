package quest

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
)

// proxy stands between a learner's program and the ClickHouse server, like
// the load balancer in front of a real one. It lets chaos hit exact moments:
// an INSERT that was stored but whose answer never arrives, or a crash right
// after the server said yes. Hoping for those moments would let a wrong
// program pass by luck.
type proxy struct {
	backend string
	srv     *http.Server
	ln      net.Listener

	mu   sync.Mutex
	drop int
	// onAck runs once, after the server answered an INSERT that arrived since
	// with success, and before the program hears about it.
	onAck func()
	// dropped counts the answers thrown away so far.
	dropped int
}

// slowFlush goes along with the INSERT that a crash waits for. If ClickHouse
// buffers that INSERT, it writes the buffer after async_insert_busy_timeout_max_ms
// (200 by default). Without this it adapts, and after a quiet second it writes
// at once: the rows are on disk 2 to 5 ms after the answer, and a loader that
// does not wait for them passes whenever the crash comes a little late.
const slowFlush = "async_insert_use_adaptive_busy_timeout=0"

func newProxy(backend string) (*proxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &proxy{backend: backend, ln: ln}
	p.srv = &http.Server{Handler: p}
	go p.srv.Serve(ln)
	return p, nil
}

func (p *proxy) URL() string  { return "http://" + p.ln.Addr().String() }
func (p *proxy) Close() error { return p.srv.Close() }

// DropAnswers throws away the answers to the next n successful INSERTs.
func (p *proxy) DropAnswers(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.drop += n
}

// AfterNextAck runs f right after the server acknowledged an INSERT.
func (p *proxy) AfterNextAck(f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onAck = f
}

func (p *proxy) Dropped() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dropped
}

// backendClient opens a connection per request: a kept one would be broken
// after a crash and blame the next request for it.
var backendClient = &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DisableCompression: true}}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		hangUp(w)
		return
	}
	uri, insert := r.URL.RequestURI(), isInsert(r, body)
	p.mu.Lock()
	armed := insert && p.onAck != nil && p.drop == 0
	p.mu.Unlock()
	if armed {
		if r.URL.RawQuery == "" {
			uri = strings.TrimSuffix(uri, "?") + "?" + slowFlush
		} else {
			uri += "&" + slowFlush
		}
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, p.backend+uri, bytes.NewReader(body))
	if err != nil {
		hangUp(w)
		return
	}
	req.Header = r.Header.Clone()
	resp, err := backendClient.Do(req)
	if err != nil { // the server is down
		hangUp(w)
		return
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	if err != nil { // the server died while it answered
		hangUp(w)
		return
	}
	if resp.StatusCode == http.StatusOK && insert {
		p.mu.Lock()
		drop := p.drop > 0
		if drop {
			p.drop--
			p.dropped++
		}
		var f func()
		if !drop && armed {
			f, p.onAck = p.onAck, nil
		}
		p.mu.Unlock()
		if drop {
			hangUp(w)
			return
		}
		if f != nil {
			f()
		}
	}
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	w.Write(answer)
}

func isInsert(r *http.Request, body []byte) bool {
	sql := r.URL.Query().Get("query") + string(body[:min(len(body), 200)])
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sql)), "INSERT")
}

// hangUp ends the connection without an answer, the way a crash does.
func hangUp(w http.ResponseWriter) {
	c, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	if t, ok := c.(*net.TCPConn); ok {
		t.SetLinger(0)
	}
	c.Close()
}
