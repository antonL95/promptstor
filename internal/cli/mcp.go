package cli

import (
	"errors"
	"io"

	"github.com/spf13/cobra"

	"github.com/antonL95/promptstor/internal/mcpserver"
)

func newMCPCommand(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Serve the library to agents over MCP on stdio",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := d.engine()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			transport := mcpserver.StdioTransport(ctx, cmd.InOrStdin(), cmd.OutOrStdout())
			err = mcpserver.New(e, d.runIn).Run(ctx, transport)
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		},
	}
}

func (d Deps) runIn(dir, name string, args ...string) ([]byte, error) {
	if d.RunIn == nil {
		return nil, errNoRunner
	}
	return d.RunIn(dir, name, args...)
}
