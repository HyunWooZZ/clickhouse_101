package quest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxyHitsExactMoments(t *testing.T) {
	stored := 0
	status := http.StatusOK
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status == http.StatusOK {
			stored++
		}
		w.WriteHeader(status)
	}))
	defer backend.Close()
	p, err := newProxy(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	send := func(sql string) (int, error) {
		resp, err := http.Post(p.URL()+"/?query="+strings.ReplaceAll(sql, " ", "%20"), "", strings.NewReader("{}"))
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, nil
	}

	p.DropAnswers(1)
	if code, err := send("SELECT 1"); err != nil || code != 200 {
		t.Fatalf("a SELECT must not use up a drop: %d, %v", code, err)
	}
	before := stored
	if _, err := send("INSERT INTO t FORMAT JSONEachRow"); err == nil {
		t.Fatal("the answer arrived although it should be dropped")
	}
	if stored != before+1 || p.Dropped() != 1 {
		t.Fatalf("stored %d more and dropped %d, want the INSERT stored once and its answer dropped", stored-before, p.Dropped())
	}

	acked := false
	p.AfterNextAck(func() { acked = true })
	status = http.StatusInternalServerError
	if code, err := send("insert into t FORMAT JSONEachRow"); err != nil || code != 500 || acked {
		t.Fatalf("a refused INSERT is no ack: %d, %v, acked %v", code, err, acked)
	}
	status = http.StatusOK
	if code, err := send("insert into t FORMAT JSONEachRow"); err != nil || code != 200 || !acked {
		t.Fatalf("want an ack: %d, %v, acked %v", code, err, acked)
	}

	backend.Close()
	if _, err := send("INSERT INTO t FORMAT JSONEachRow"); err == nil {
		t.Fatal("got an answer from a server that is down")
	}
}
