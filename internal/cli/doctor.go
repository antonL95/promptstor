package cli

import (
	"errors"
	"io"

	"github.com/spf13/cobra"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/notify"
	"github.com/antonL95/promptstor/internal/tui"
)

const exitCancelled = 130

func (d Deps) prompter(in io.Reader, out io.Writer, opt doctor.Options) doctor.Prompter {
	switch {
	case opt.JSON:
		return doctor.LinePrompter(in, io.Discard, d.TTY, true)
	case !opt.Yes && d.interactive():
		return tui.New(in, out, d.Term, d.Env.Getenv)
	}
	return doctor.LinePrompter(in, out, d.TTY, opt.Yes)
}

func (d Deps) interactive() bool {
	if !d.TTY || !d.OutTTY || d.Term == nil {
		return false
	}
	return d.Env.Getenv == nil || d.Env.Getenv("TERM") != "dumb"
}

func newDoctorCommand(d Deps) *cobra.Command {
	var opt doctor.Options
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Set up PromptStor on the first run, then report and resolve drift",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := d.engine()
			if err != nil {
				return err
			}
			if opt.Project, err = absolute(opt.Project); err != nil {
				return err
			}
			opt.Notifier = notify.Desktop{Run: d.run}
			opt.Reconfigure = d.engineFor
			opt.Stderr = cmd.ErrOrStderr()
			p := d.prompter(cmd.InOrStdin(), cmd.OutOrStdout(), opt)
			code, err := doctor.Run(e, p, cmd.OutOrStdout(), opt)
			if errors.Is(err, doctor.ErrCancelled) {
				cmd.SilenceErrors = true
				var signalled doctor.Signalled
				if errors.As(err, &signalled) {
					return errors.Join(signalled, ExitCode(exitCancelled))
				}
				return ExitCode(exitCancelled)
			}
			if err != nil && opt.Check {
				return errors.Join(err, ExitCode(code))
			}
			if err != nil {
				return err
			}
			if code != 0 {
				return ExitCode(code)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&opt.DryRun, "dry-run", false, "show what would change and write nothing; on the first run add --details for a preview")
	cmd.Flags().BoolVar(&opt.Check, "check", false, "report drift without asking; exit 0 when clean, 1 on drift, 2 on error")
	cmd.Flags().BoolVar(&opt.Notify, "notify", false, "send a notification with the check result")
	cmd.Flags().BoolVar(&opt.Yes, "yes", false, "take the default answer to every question")
	cmd.Flags().BoolVar(&opt.Details, "details", false, "on the first run, also show the tool table, the differences, the preview and every file written")
	cmd.Flags().BoolVar(&opt.JSON, "json", false, "print JSON instead of text and take the default answers; the first run also needs --yes or --dry-run")
	cmd.Flags().StringVar(&opt.Primary, "primary", "", "use this tool as the primary on the first run")
	cmd.Flags().StringSliceVar(&opt.Tools, "tools", nil, "keep these tools in sync on the first run")
	cmd.Flags().StringVar(&opt.Project, "project", "", "also include the project in this directory")
	return cmd
}
