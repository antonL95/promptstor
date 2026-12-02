package doctor

import (
	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/mdimport"
	"github.com/antonL95/promptstor/internal/mdrules"
)

const (
	boostBegin = "<laravel-boost-guidelines>"
	boostEnd   = "</laravel-boost-guidelines>"
)

var readerSyntax = map[string]mdimport.Syntax{
	adapter.ClaudeCode:  mdimport.Claude,
	adapter.GeminiCLI:   mdimport.Gemini,
	adapter.Antigravity: mdimport.Antigravity,
}

func removeOptions(reader string) mdrules.RemoveOptions {
	var opt mdrules.RemoveOptions
	if syn, ok := readerSyntax[reader]; ok {
		opt.Keep = func(line string) bool { return mdimport.OnlyImports(line, syn) }
	}
	if reader == adapter.ClaudeCode {
		opt.Opaque = []mdrules.Block{{Begin: boostBegin, End: boostEnd}}
	}
	return opt
}
