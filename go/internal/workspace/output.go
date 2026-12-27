package workspace

import (
	"fmt"
	"io"
	"os"
)

// output is where mudev's own progress lines go.
//
// git writes its transfer progress straight to the terminal, so mudev's job is
// to say which repository and which remote that progress belongs to: a fetch
// of a million objects looks identical whether it is coming from the mirror
// next door or from the other side of the internet.
type output struct {
	w io.Writer
}

func newOutput(w io.Writer) output {
	if w == nil {
		w = os.Stdout
	}

	return output{w: w}
}

// printf writes a top-level line: one checkout, one decision.
func (o output) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(o.w, format+"\n", args...)
}

// stepf writes an indented line underneath, for the individual git operations
// a checkout is made of.
func (o output) stepf(format string, args ...any) {
	_, _ = fmt.Fprintf(o.w, "  "+format+"\n", args...)
}

// warnf reports something the user should know about that does not stop the
// run.
func (o output) warnf(format string, args ...any) {
	_, _ = fmt.Fprintf(o.w, "warning: "+format+"\n", args...)
}

// The colours of the old release tool: green for what is being changed, blue
// for what already is as wanted, red for the release tag and for errors.
const (
	red   = "31"
	green = "32"
	blue  = "34"
)

// paint colours text for a terminal. Anything else (a pipe, a CI log) and a
// set NO_COLOR get it plain.
func (o output) paint(colour string, text string) string {
	file, ok := o.w.(*os.File)
	if !ok || os.Getenv("NO_COLOR") != "" {
		return text
	}

	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return text
	}

	return "\033[" + colour + "m" + text + "\033[0m"
}
