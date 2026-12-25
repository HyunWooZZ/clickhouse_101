// quest is the learner's companion in the terminal.
//
//	quest status          levels, quests, and progress
//	quest show [id]       what to do in a quest (the one you are on by default);
//	                      --full adds the SLA and why each SLO has its target
//	quest check <id>      run and grade a quest
//	quest hint <id>       reveal the next hint (costs points)
//	quest pledge          declare a no-AI run
//	quest up | down       start or stop the lab's ClickHouse server
//	quest sql             open a SQL client on it
//	                      up, down, and sql take --server 1, 2, or 3 for a server
//	                      of the cluster (from L6 on), and up takes --cluster, or
//	                      --prometheus for the cluster and Prometheus (L9), or
//	                      --mysql for the web shop's MySQL (L15), or --kafka for
//	                      the single server and Kafka (L16)
//	quest mysql -q "..."  run SQL in the web shop's MySQL
//	quest doctor          diagnose the lab environment
//	quest reset <level>   restore a level's starter code (add --notes to reset notes too)
//	quest save            commit your record (record/) to push to your own repository
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"clickhouse101/internal/lab"
	"clickhouse101/internal/quest"
)

// errNotPassed makes `quest check` exit with status 2 when the quest ran but
// did not pass, so scripts and CI can tell it apart from a broken environment.
var errNotPassed = errors.New("quest not passed")

// errPrepared makes `quest check` exit with status 3 when it only set up
// something for the learner to do (or asked for a prediction first).
var errPrepared = errors.New("quest prepared")

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, errNotPassed) {
			os.Exit(2)
		}
		if errors.Is(err, errPrepared) {
			os.Exit(3)
		}
		fmt.Fprintln(os.Stderr, "quest:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	root, err := findRoot()
	if err != nil {
		return err
	}
	levels, err := quest.LoadLevels(root)
	if err != nil {
		return err
	}
	prog, err := quest.LoadProgress(root)
	if err != nil {
		return err
	}
	if prog.MovedFrom != "" {
		fmt.Printf("📦 Moved your progress from %s to %s/. `quest save` keeps it in your own repository.\n\n",
			rel(root, prog.MovedFrom), quest.RecordDir)
	}
	cmd := "status"
	if len(args) > 0 {
		cmd = args[0]
	}
	needID := func() (*quest.Level, *quest.Quest, error) {
		if len(args) < 2 {
			return nil, nil, fmt.Errorf("usage: quest %s <quest-id>", cmd)
		}
		return quest.Find(levels, args[1])
	}

	switch cmd {
	case "status":
		status(levels, prog)
		return nil
	case "show":
		full := slices.Contains(args, "--full")
		args = slices.DeleteFunc(args, func(a string) bool { return a == "--full" })
		if len(args) < 2 {
			l, q := quest.Current(levels, prog)
			if q == nil {
				fmt.Println("Every quest is passed 🎉 Pick one to look at again: quest show <id>")
				return nil
			}
			return show(root, l, q, prog.Record(q.ID), full)
		}
		l, q, err := needID()
		if err != nil {
			return err
		}
		return show(root, l, q, prog.Record(q.ID), full)
	case "hint":
		_, q, err := needID()
		if err != nil {
			return err
		}
		return hint(q, prog)
	case "pledge":
		prog.NoAI = true
		fmt.Println("🧠 Pledged: you solve these quests without AI assistance. When stuck, use `quest hint` and the official docs.")
		if err := prog.Save(); err != nil {
			return err
		}
		return prog.Log(quest.Event{Kind: "pledge"})
	case "check":
		l, q, err := needID()
		if err != nil {
			return err
		}
		return check(root, levels, l, q, prog)
	case "up", "down", "sql":
		return server(root, cmd, args[1:])
	case "mysql":
		return shopSQL(root, args[1:])
	case "doctor":
		return doctor(root)
	case "reset":
		if len(args) < 2 {
			return errors.New("usage: quest reset <level-id> [--notes]")
		}
		l, err := quest.FindLevel(levels, args[1])
		if err != nil {
			return err
		}
		withNotes := len(args) > 2 && args[2] == "--notes"
		backup, err := quest.Reset(root, l, withNotes)
		if err != nil {
			return err
		}
		what := "code"
		if withNotes {
			what = "code and notes"
		}
		fmt.Printf("↩️  %s %s restored to the last commit. Your previous files are in %s\n", l.ID, what, rel(root, backup))
		return nil
	case "save":
		return save(root, prog)
	default:
		return fmt.Errorf("unknown command %q (status | show | check | hint | pledge | up | down | sql | mysql | doctor | reset | save)", cmd)
	}
}

func status(levels []*quest.Level, prog *quest.Progress) {
	badge := ""
	if prog.NoAI {
		badge = "  🧠 no-AI run"
	}
	fmt.Printf("Partition Studio · score %d%s\n\n", prog.Total(), badge)
	for _, l := range levels {
		fmt.Printf("Act %d · %s %s  (📖 %s)\n", l.Act, l.ID, l.Title, l.Book)
		for _, q := range l.Quests {
			r := prog.Record(q.ID)
			mark := "⬜"
			if r.Passed {
				mark = "✅"
			}
			fmt.Printf("  %s %s %-6s %s  [%d/%d pts]\n", mark, quest.Icons[q.Type], q.ID, q.Title, r.Score, q.Points)
		}
		fmt.Println()
	}
	fmt.Println("Next:", next(levels, prog))
}

func show(root string, l *quest.Level, q *quest.Quest, r *quest.QuestRecord, full bool) error {
	brief, err := quest.Brief(root, l, q, r, full)
	if err != nil {
		return err
	}
	fmt.Print(brief)
	return nil
}

// next names the quest to go on with.
func next(levels []*quest.Level, prog *quest.Progress) string {
	_, q := quest.Current(levels, prog)
	if q == nil {
		return "every quest is passed 🎉"
	}
	return fmt.Sprintf("quest show   (%s · %s)", q.ID, q.Title)
}

func hint(q *quest.Quest, prog *quest.Progress) error {
	r := prog.Record(q.ID)
	if r.HintsUsed >= len(q.Hints) {
		fmt.Println("No more hints. Follow the official docs links in the guide.")
		return nil
	}
	r.HintsUsed++
	n := len(q.Hints)
	cost := quest.HintCost(q.Points, n, r.HintsUsed) - quest.HintCost(q.Points, n, r.HintsUsed-1)
	fmt.Printf("💡 Hint %d/%d (-%d pts when you pass)\n%s\n", r.HintsUsed, n, cost, strings.TrimSpace(q.Hints[r.HintsUsed-1]))
	if err := prog.Save(); err != nil {
		return err
	}
	return prog.Log(quest.Event{Kind: "hint", Quest: q.ID, Hint: r.HintsUsed})
}

func check(root string, levels []*quest.Level, l *quest.Level, q *quest.Quest, prog *quest.Progress) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runner := &quest.Runner{
		Root:   root,
		Server: lab.New(root),
		Out:    os.Stdout,
	}
	r := prog.Record(q.ID)
	passed, prepared, sli, err := runner.Check(ctx, l, q)
	if err != nil {
		return err
	}
	if prepared {
		return errPrepared
	}
	r.Attempts++
	if sli != nil {
		r.LastSLI = sli
	}
	if passed {
		r.Pass(q.Points, len(q.Hints))
		fmt.Printf("\n🏆 %s passed! %d pts (%d hints used)\n", q.ID, r.Score, r.HintsUsed)
		if q.Review != "" {
			fmt.Printf("\n🔍 Review\n%s\n", indent(strings.TrimSpace(q.Review)))
		}
	} else {
		advice, err := quest.Advice(root, l, q, sli)
		if err != nil {
			return err
		}
		fmt.Print(advice)
		fmt.Printf("\n🔁 Not yet. Attempt %d. Stuck? `quest hint %s`\n", r.Attempts, q.ID)
	}
	if err := prog.Save(); err != nil {
		return err
	}
	result := "fail"
	if passed {
		result = "pass"
	}
	if err := prog.Log(quest.Event{Kind: "check", Quest: q.ID, Result: result, Score: r.Score, SLI: sli}); err != nil {
		return err
	}
	if !passed {
		return errNotPassed
	}
	fmt.Println("\n▶ Next:", next(levels, prog))
	return nil
}

// save commits the record so the learner can push it to their own
// repository. The course repository never receives it.
func save(root string, prog *quest.Progress) error {
	passed := 0
	for _, r := range prog.Quests {
		if r.Passed {
			passed++
		}
	}
	hash, err := quest.SaveRecord(root, fmt.Sprintf("Quest record: %d pts, %d passed", prog.Total(), passed))
	if errors.Is(err, quest.ErrNothingToSave) {
		fmt.Println("📦 Your record has not changed since the last save.")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Printf("📦 Saved your record (%s/) in commit %s. Push it to your own repository to keep it:\n", quest.RecordDir, hash)
	fmt.Println("     git push                                 if this repository is your fork")
	fmt.Println("     gh repo fork --remote && git push -u origin HEAD")
	fmt.Println("                                              if you opened the course repository itself")
	return nil
}

// server runs quest up, down, and sql on the lab's single server, or on the
// cluster: --server picks one of its servers, up --cluster means all of them.
func server(root, cmd string, args []string) error {
	ctx := context.Background()
	single, cluster := lab.New(root), lab.NewCluster(root)
	one, args, err := pickServer(cluster, args)
	if err != nil {
		return err
	}
	switch {
	case cmd == "up" && one == nil && slices.Equal(args, []string{"--kafka"}):
		kafka := lab.NewKafka(root)
		if err := errors.Join(single.Start(ctx), kafka.Start(ctx)); err != nil {
			return err
		}
		fmt.Printf("🟢 ClickHouse and Kafka are up. Kafka answers at %s\n", kafka.Addr())
	case cmd == "sql" && one != nil:
		// A server that was stopped on purpose stays down.
		if !one.Running() {
			return errors.New("that server is down: quest up --cluster starts all three")
		}
		return sql(one, args)
	case cmd == "sql":
		if err := single.Start(ctx); err != nil {
			return err
		}
		return sql(single, args)
	case cmd == "up" && one == nil && slices.Equal(args, []string{"--mysql"}):
		return upShop(ctx, single)
	case len(args) > 0 && !(cmd == "up" && one == nil && (slices.Equal(args, []string{"--cluster"}) || slices.Equal(args, []string{"--prometheus"}))):
		return fmt.Errorf("quest %s does not take %q", cmd, strings.Join(args, " "))
	case cmd == "up" && one != nil:
		if err := one.Start(ctx); err != nil {
			return err
		}
		fmt.Println("🟢 The server is up.")
	case cmd == "up" && len(args) > 0:
		if err := cluster.Start(ctx); err != nil {
			return err
		}
		fmt.Println("🟢 Three servers are up. Open a SQL client with: quest sql --server 1")
		if args[0] == "--prometheus" {
			p := cluster.Prometheus()
			if err := p.Start(ctx, filepath.Join(root, "levels", "L9-the-pager", "alerts.yml")); err != nil {
				return err
			}
			fmt.Printf("🟢 Prometheus is up: %s/alerts\n", p.URL())
		}
	case cmd == "up":
		if err := single.Start(ctx); err != nil {
			return err
		}
		fmt.Println("🟢 ClickHouse is up. Open a SQL client with: quest sql")
	case one != nil:
		if err := one.Stop(); err != nil {
			return err
		}
		fmt.Println("⚪ The server is stopped. Its tables are kept.")
	default:
		if err := errors.Join(single.Stop(), single.MySQL().Stop(), lab.NewKafka(root).Stop(), cluster.Prometheus().Stop(), cluster.Stop()); err != nil {
			return err
		}
		fmt.Println("⚪ ClickHouse is stopped. Your tables are kept.")
	}
	return nil
}

// pickServer takes "--server N" out of args.
func pickServer(c *lab.Cluster, args []string) (*lab.Server, []string, error) {
	i := slices.Index(args, "--server")
	if i < 0 {
		return nil, args, nil
	}
	n := 0
	if i+1 < len(args) {
		n, _ = strconv.Atoi(args[i+1])
	}
	if n < 1 || n > lab.Size {
		return nil, nil, fmt.Errorf("--server needs a number from 1 to %d", lab.Size)
	}
	return c.Servers[n-1], slices.Concat(args[:i], args[i+2:]), nil
}

// sql hands the terminal to clickhouse client, with any extra arguments.
func sql(s *lab.Server, args []string) error {
	cmd := exec.Command(s.Bin, append([]string{"client", "--host", "127.0.0.1", "--port", strconv.Itoa(s.TCPPort)}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func doctor(root string) error {
	ok := true
	for _, c := range quest.Doctor(context.Background(), lab.New(root)) {
		mark := "✅"
		if !c.OK {
			mark, ok = "❌", false
		}
		fmt.Printf("%s %-20s %s\n", mark, c.Name, c.Detail)
		if !c.OK && c.Fix != "" {
			fmt.Printf("   ↳ %s\n", c.Fix)
		}
	}
	if !ok {
		return errors.New("some checks failed")
	}
	fmt.Println("\nAll good. Happy questing.")
	return nil
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "internal", "lab", "config.xml")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "levels")); err == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("run quest inside the ClickHouse Quest repository (levels/ not found)")
		}
		dir = parent
	}
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}

func rel(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil {
		return r
	}
	return p
}
