package cli

import (
	"cmp"
	"fmt"
	"io"
	"slices"

	"github.com/spf13/cobra"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/preview"
)

type syncFlags struct {
	dryRun         bool
	verbose        bool
	project        string
	replaceSymlink []string
}

func newSyncCommand(d Deps) *cobra.Command {
	var f syncFlags
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Write the library into every selected tool",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSync(cmd.OutOrStdout(), d, f)
		},
	}
	cmd.Flags().BoolVar(&f.dryRun, "dry-run", false, "print the changes without writing them")
	cmd.Flags().BoolVar(&f.verbose, "verbose", false, "list every symlinked or externally managed file that was skipped")
	cmd.Flags().StringVar(&f.project, "project", "", "also sync the project in this directory")
	cmd.Flags().StringArrayVar(&f.replaceSymlink, "replace-symlink", nil, "replace this symlink with a file")
	return cmd
}

func runSync(w io.Writer, d Deps, f syncFlags) error {
	e, err := d.engine()
	if err != nil {
		return err
	}
	root, err := absolute(f.project)
	if err != nil {
		return err
	}
	var opt plan.Options
	for _, path := range f.replaceSymlink {
		abs, err := absolute(path)
		if err != nil {
			return err
		}
		e.Config.ReplaceSymlinks = append(e.Config.ReplaceSymlinks, abs)
	}
	out := &printer{w: w}
	if f.dryRun {
		p, err := e.Plan(root, opt)
		if err != nil {
			return err
		}
		blocked := printPlan(out, p, f.verbose)
		printReplaced(out, e, p)
		return cmp.Or(out.done(), outcome(blocked))
	}
	result, p, err := e.Sync(root, opt)
	if err != nil {
		return err
	}
	blocked := printPlan(out, p, f.verbose)
	printReplaced(out, e, p)
	printResult(out, result)
	again, err := d.engineFor(e.Config)
	if err != nil {
		return err
	}
	next, err := again.Plan(root, opt)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(next.Changes, writes) {
		again.Extend = result.SnapshotID
		second, _, err := again.Sync(root, opt)
		if err != nil {
			return err
		}
		if second.SnapshotID == result.SnapshotID {
			second.SnapshotID = ""
		}
		printResult(out, second)
	}
	return cmp.Or(out.done(), outcome(blocked))
}

func writes(c plan.FileChange) bool {
	return c.Blocked == "" && (c.Op != plan.OpNoop || len(c.Removed) > 0)
}

func printResult(w *printer, result plan.ApplyResult) {
	if result.SnapshotID != "" {
		w.printf("snapshot %s\n", result.SnapshotID)
	}
	for _, path := range result.Written {
		w.printf("wrote %s\n", path)
	}
}

func outcome(blocked int) error {
	if blocked > 0 {
		return fmt.Errorf("%d blocked", blocked)
	}
	return nil
}

func printReplaced(w *printer, e engine.Engine, p engine.Plan) {
	for _, note := range doctor.ReplacedOriginals(e, p) {
		w.printf("%s\n", note)
	}
}

func printPlan(w *printer, p engine.Plan, verbose bool) int {
	if w.err != nil {
		return 0
	}
	blocked, err := preview.Plan(w.w, p, preview.Options{Diffs: true, Verbose: verbose})
	w.err = err
	return blocked
}
