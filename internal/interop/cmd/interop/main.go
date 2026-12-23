// Command interop runs the interoperability harness: it records what the reference implementations of KCP do
// with a fixed set of inputs, and compares the records of two subjects.
//
//	interop run [-subjects kcp-cli,kcp-mcp,...]   run the subjects and replace their records
//	interop compare <subject> <subject>           print the differences between two subjects' records
//	interop reports                               regenerate the comparison and fixture reports from the records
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

	"github.com/descoped/descoped-kcp/internal/interop"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "interop:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: interop run|compare|reports")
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
		return interop.WriteReports(root)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// build is .interop/build.json, written by the setup script.
type build struct {
	Upstream  map[string]string `json:"upstream"`
	Toolchain map[string]string `json:"toolchain"`
	Built     map[string]bool   `json:"built"`
}

func runSubjects(root string, args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	only := flags.String("subjects", "", "comma-separated subjects to run (default: every subject that is built)")
	timeout := flags.Duration("timeout", 60*time.Second, "time limit of one run of a tool")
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

	home, err := os.MkdirTemp("", "interop-home-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	env := interop.Env{Root: root, Work: work, Home: home, Timeout: *timeout}

	all := []interop.Subject{interop.NewCLI(env), interop.NewMCP(env), interop.NewPython(env), interop.NewJava(env)}
	var subjects []interop.Subject
	for _, s := range all {
		wanted := *only == "" || slices.Contains(strings.Split(*only, ","), s.Name())
		switch {
		case wanted && b.Built[s.Name()]:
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

	// What produced the records: the pinned upstream, the toolchain and each subject's version.
	ref := map[string]any{
		"upstream":  b.Upstream,
		"toolchain": b.Toolchain,
		"platform":  runtime.GOOS + "/" + runtime.GOARCH,
	}
	versions := map[string]string{}
	for _, s := range all {
		if b.Built[s.Name()] {
			v, err := s.Version(ctx)
			if err != nil {
				return err
			}
			versions[s.Name()] = v
		}
	}
	ref["subjects"] = versions
	out, err := json.MarshalIndent(ref, "", "  ")
	if err != nil {
		return err
	}
	refFile := filepath.Join(root, filepath.FromSlash(interop.DataDir), "reference.json")
	if err := os.WriteFile(refFile, append(out, '\n'), 0o644); err != nil {
		return err
	}
	return interop.WriteReports(root)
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
