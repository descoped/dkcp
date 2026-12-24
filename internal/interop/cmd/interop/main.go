// Command interop runs the interoperability harness: it records what dkcp and the reference implementations of KCP
// do with a fixed set of inputs, compares the records, and writes docs/interop-report.md.
//
//	interop run [-subjects kcp-cli,kcp-mcp,...]   run the subjects and replace their records
//	interop compare <subject> <subject>           print the differences between two subjects' records
//	interop reports                               regenerate every report from the records
//	interop smoke <dkcp binary>                   ask the built command a few of the same questions
//
// Run it from the repository root. The reference tools are built by `just interop-setup` into the directory
// named by INTEROP_DIR (default .interop).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/descoped/dkcp/internal/interop"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "interop:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: interop run|compare|reports|smoke")
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(interop.FixturesDir))); err != nil {
		return fmt.Errorf("run from the repository root: %w", err)
	}
	switch args[0] {
	case "run":
		return runSubjects(root, args[1:])
	case "compare":
		return compare(root, args[1:])
	case "reports":
		return writeReports(root)
	case "smoke":
		if len(args) != 2 {
			return fmt.Errorf("usage: interop smoke <dkcp binary>")
		}
		bin, err := filepath.Abs(args[1])
		if err != nil {
			return err
		}
		n, err := interop.Smoke(context.Background(), root, bin)
		if err != nil {
			return err
		}
		fmt.Printf("interop: the built command gives the %d answers of the records it was asked for\n", n)
		return nil
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// build is .interop/build.json, written by the setup script.
type build struct {
	Upstream map[string]string `json:"upstream"`
	// Libraries are the versions of the libraries the setup fixes; Toolchain is what this machine has.
	Libraries map[string]string `json:"libraries"`
	Toolchain map[string]string `json:"toolchain"`
	Built     map[string]bool   `json:"built"`
}

func runSubjects(root string, args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	only := flags.String("subjects", "", "comma-separated subjects to run (default: every subject that is built)")
	timeout := flags.Duration("timeout", 60*time.Second, "time limit of one run of a tool")
	recordHost := flags.Bool("record-host", false,
		"write this machine and its toolchain to host.json, for records made here that will be committed")
	if err := flags.Parse(args); err != nil {
		return err
	}

	workRel := os.Getenv("INTEROP_DIR")
	if workRel == "" {
		workRel = ".interop"
	}
	if filepath.IsAbs(workRel) {
		return fmt.Errorf("INTEROP_DIR must be relative to the repository root")
	}
	work := filepath.Join(root, workRel)
	var b build
	data, err := os.ReadFile(filepath.Join(work, "build.json"))
	if err != nil {
		return fmt.Errorf("the reference tools are not built; run `just interop-setup`: %w", err)
	}
	if err := json.Unmarshal(data, &b); err != nil {
		return fmt.Errorf("build.json: %w", err)
	}
	if b.Libraries == nil {
		return fmt.Errorf("build.json is from an older setup; run `just interop-setup` again")
	}

	home, err := os.MkdirTemp("", "interop-home-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	env := interop.Env{Root: root, Work: work, Home: home, Timeout: *timeout}

	all := []interop.Subject{interop.NewDkcp(root), interop.NewCLI(env), interop.NewMCP(env), interop.NewPython(env), interop.NewJava(env)}
	var subjects []interop.Subject
	for _, s := range all {
		wanted := *only == "" || slices.Contains(strings.Split(*only, ","), s.Name())
		switch {
		case wanted && (b.Built[s.Name()] || s.Name() == interop.DkcpName):
			subjects = append(subjects, s)
		case wanted:
			fmt.Printf("%-10s not built; its committed records are left as they are\n", s.Name())
		}
	}
	if len(subjects) == 0 {
		return fmt.Errorf("no subject to run")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := interop.Generate(filepath.Join(work, interop.GeneratedDir)); err != nil {
		return err
	}
	runner := interop.Runner{Env: env, WorkRel: filepath.ToSlash(workRel), Log: os.Stdout}
	if err := runner.Run(ctx, subjects); err != nil {
		return err
	}
	if err := interop.WriteTranscripts(ctx, env, b.Built); err != nil {
		return err
	}

	// What the records describe: the pinned upstream and the version of each subject that ran. This is the same
	// on every machine, and `just interop` checks it with the records.
	ran := interop.Reference{Upstream: b.Upstream, Subjects: map[string]string{}, Libraries: b.Libraries}
	for _, s := range subjects {
		if s.Name() == interop.DkcpName {
			continue // reference.json identifies the reference
		}
		v, err := s.Version(ctx)
		if err != nil {
			return err
		}
		ran.Subjects[s.Name()] = v
	}
	committed, err := interop.ReadReference(root)
	if err != nil {
		return err
	}
	if err := interop.WriteReference(root, committed.Merge(ran)); err != nil {
		return err
	}
	if err := reportHost(root, interop.Host{Platform: runtime.GOOS + "/" + runtime.GOARCH, Toolchain: b.Toolchain}, *recordHost); err != nil {
		return err
	}
	return writeReports(root)
}

// writeReports writes the reports and fails when a difference between dkcp and the reference is unclassified, or
// when the classification names one that does not occur.
func writeReports(root string) error {
	problems, err := interop.WriteReports(root)
	if err != nil {
		return err
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("the comparison of dkcp with the reference has %d problems:\n  %s\n"+
		"Look at each one, then correct dkcp or testdata/interop/classification.json; see docs/interop.md",
		len(problems), strings.Join(problems, "\n  "))
}

// reportHost compares this machine with the one the committed records were made on. That machine is recorded,
// not checked: the records are expected to be the same elsewhere, and when they are not, another Node, Python
// or JDK is the first thing to rule out. The file is written only on request or when there is none, so that a
// run on another machine leaves the tree as it was.
func reportHost(root string, here interop.Host, record bool) error {
	recorded, found, err := interop.ReadHost(root)
	if err != nil {
		return err
	}
	if record || !found {
		return interop.WriteHost(root, here)
	}
	diffs := recorded.Differences(here)
	if len(diffs) == 0 {
		return nil
	}
	fmt.Println("interop: this machine is not the one the committed records were made on:")
	for _, d := range diffs {
		fmt.Println("  " + d)
	}
	fmt.Println("  If the records differ, that may be why. Pass -record-host when you commit records made here.")
	return nil
}

func compare(root string, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: interop compare <subject> <subject>")
	}
	bySubject, err := interop.LoadRecords(root)
	if err != nil {
		return err
	}
	for _, name := range args {
		if _, ok := bySubject[name]; !ok {
			return fmt.Errorf("no records for subject %q", name)
		}
	}
	return interop.WriteDifferences(os.Stdout, args[0], args[1], interop.Compare(bySubject[args[0]], bySubject[args[1]]))
}
