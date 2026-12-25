package lab

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// KafkaVersion is the Apache Kafka release scripts/get-kafka.sh installs.
const KafkaVersion = "4.4.0"

//go:embed kafka.xml
var kafkaTemplate string

// Kafka is the lab's Kafka: one node that is broker and controller at once, a
// plain process next to the ClickHouse server.
type Kafka struct {
	home string // where Kafka is installed
	dir  string // config, data, logs, and the pid file
	port int    // for clients; the one after it is the controller's
}

// NewKafka returns the Kafka of the course at root.
func NewKafka(root string) *Kafka {
	return &Kafka{home: filepath.Join(root, "bin", "kafka"), dir: filepath.Join(root, ".quest", "kafka"), port: kafkaPort()}
}

func kafkaPort() int { return port("QUEST_KAFKA_PORT", 29092) }

// writeKafkaConfig tells the server at dir where Kafka is.
func writeKafkaConfig(dir string, port int) error {
	d := filepath.Join(dir, "config.d")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d, "kafka.xml"), []byte(strings.ReplaceAll(kafkaTemplate, "{{kafka_port}}", strconv.Itoa(port))), 0o644)
}

func (k *Kafka) Addr() string       { return fmt.Sprintf("127.0.0.1:%d", k.port) }
func (k *Kafka) configPath() string { return filepath.Join(k.dir, "server.properties") }
func (k *Kafka) pidPath() string    { return filepath.Join(k.dir, "kafka.pid") }
func (k *Kafka) logPath() string    { return filepath.Join(k.dir, "kafka.log") }

// Tools is where Kafka's own command line tools are.
func (k *Kafka) Tools() string { return filepath.Join(k.home, "bin") }

// jars is every library of Kafka, as Java's -cp takes it.
func (k *Kafka) jars() string { return filepath.Join(k.home, "libs", "*") }

// Installed reports whether Kafka is there, as an error that says what to do.
func (k *Kafka) Installed() error {
	if _, err := os.Stat(filepath.Join(k.home, "libs", "kafka_2.13-"+KafkaVersion+".jar")); err != nil {
		return fmt.Errorf("Kafka %s is not installed: run `make tools-kafka` (%w)", KafkaVersion, err)
	}
	return nil
}

// Client returns a client of this Kafka. Close it.
func (k *Kafka) Client(opts ...kgo.Opt) (*kgo.Client, error) {
	return kgo.NewClient(append([]kgo.Opt{kgo.SeedBrokers(k.Addr())}, opts...)...)
}

// Start starts Kafka, if it is not up yet, and returns once it answers.
func (k *Kafka) Start(ctx context.Context) error {
	if err := k.Installed(); err != nil {
		return err
	}
	if k.pid() != 0 {
		return k.waitReady(ctx, nil)
	}
	data := filepath.Join(k.dir, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		return err
	}
	conf := fmt.Sprintf(`# Written by quest: internal/lab/kafka.go
process.roles=broker,controller
node.id=1
controller.quorum.voters=1@127.0.0.1:%[2]d
listeners=PLAINTEXT://127.0.0.1:%[1]d,CONTROLLER://127.0.0.1:%[2]d
advertised.listeners=PLAINTEXT://127.0.0.1:%[1]d
controller.listener.names=CONTROLLER
listener.security.protocol.map=PLAINTEXT:PLAINTEXT,CONTROLLER:PLAINTEXT
log.dirs=%[3]s
# A misspelled topic should be an error, not a new topic.
auto.create.topics.enable=false
num.partitions=3
default.replication.factor=1
min.insync.replicas=1
offsets.topic.replication.factor=1
offsets.topic.num.partitions=1
transaction.state.log.replication.factor=1
transaction.state.log.min.isr=1
share.coordinator.state.topic.replication.factor=1
share.coordinator.state.topic.min.isr=1
group.initial.rebalance.delay.ms=0
# Nobody needs a permission, until quest takes one away.
authorizer.class.name=org.apache.kafka.metadata.authorizer.StandardAuthorizer
allow.everyone.if.no.acl.found=true
`, k.port, k.port+1, data)
	if err := os.WriteFile(k.configPath(), []byte(conf), 0o644); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(data, "meta.properties")); err != nil {
		format := exec.CommandContext(ctx, "java", "-Xmx128m", "-XX:TieredStopAtLevel=1", "-cp", k.jars(),
			"kafka.tools.StorageTool", "format", "--cluster-id", "Q2xpY2tIb3VzZVF1ZXN0MA", "--config", k.configPath())
		if out, err := format.CombinedOutput(); err != nil {
			return fmt.Errorf("Kafka cannot prepare its disk: %w\n%s", err, out)
		}
	}
	out, err := os.Create(k.logPath())
	if err != nil {
		return err
	}
	defer out.Close()
	cmd := exec.Command("java", "-Xms128m", "-Xmx320m", "-XX:+UseSerialGC", "-Djava.awt.headless=true",
		"-Dkafka.logs.dir="+filepath.Join(k.dir, "logs"), "-Dlog4j2.configurationFile="+filepath.Join(k.home, "config", "log4j2.yaml"),
		"-cp", k.jars(), "kafka.Kafka", k.configPath())
	cmd.Dir, cmd.Stdout, cmd.Stderr = k.dir, out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("Kafka needs Java, see `quest doctor`: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	if err := os.WriteFile(k.pidPath(), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); err != nil {
		return err
	}
	return k.waitReady(ctx, exited)
}

func (k *Kafka) waitReady(ctx context.Context, exited <-chan error) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cl, err := k.Client()
	if err != nil {
		return err
	}
	defer cl.Close()
	for {
		ping, done := context.WithTimeout(ctx, time.Second)
		err := cl.Ping(ping)
		done()
		if err == nil {
			return nil
		}
		select {
		case <-exited:
			b, _ := os.ReadFile(k.logPath())
			return fmt.Errorf("Kafka stopped while starting; %s ends with:\n%s", k.logPath(), b[max(0, len(b)-1500):])
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			return fmt.Errorf("Kafka does not answer at %s; see %s", k.Addr(), k.logPath())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Reset starts Kafka with an empty disk: no topics, and no consumer group that
// remembers an offset or waits for a member that is dead.
func (k *Kafka) Reset(ctx context.Context) error {
	if err := k.Installed(); err != nil {
		return err
	}
	if err := k.end(syscall.SIGKILL); err != nil {
		return err
	}
	if err := os.RemoveAll(k.dir); err != nil {
		return err
	}
	return k.Start(ctx)
}

// Stop shuts Kafka down cleanly, if it runs. Its topics are kept.
func (k *Kafka) Stop() error { return k.end(syscall.SIGTERM) }

func (k *Kafka) end(sig syscall.Signal) error {
	pid := k.pid()
	if pid == 0 {
		return nil
	}
	if err := syscall.Kill(pid, sig); err != nil {
		return err
	}
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if !k.owns(pid) {
			return nil
		}
	}
	return fmt.Errorf("Kafka (pid %d) is still running", pid)
}

// Running reports whether the lab's Kafka process exists.
func (k *Kafka) Running() bool { return k.pid() != 0 }

func (k *Kafka) pid() int {
	b, err := os.ReadFile(k.pidPath())
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || !k.owns(pid) {
		return 0
	}
	return pid
}

// owns reports whether pid is this Kafka, as Server.owns does.
func (k *Kafka) owns(pid int) bool {
	out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "stat=,command=").Output()
	if err != nil {
		return false
	}
	stat, command, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	return !strings.HasPrefix(stat, "Z") && strings.Contains(command, k.configPath())
}
