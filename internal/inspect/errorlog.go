package inspect

import (
	"regexp"
	"runtime"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
)

// Error log files are stopped like access log files, with one difference:
// nginx has no "error_log off", and several error_log lines of one level all
// write. A block that writes no error log file therefore has its own error_log
// lines kept as marked comments and a marked error_log to the null device.
const (
	// markerNoErrorFile precedes the error_log to the null device that stops
	// the error log files of a server, or of every server in nginx.conf.
	markerNoErrorFile = "# nginx-ui: no error log file"
	// errorDisabledPrefix starts the comment that keeps an error_log of a
	// person's own while its block writes no file.
	errorDisabledPrefix = "# nginx-ui error log file off: "
)

// errorDisabledLine matches a kept error_log, with its indent and line ending.
var errorDisabledLine = regexp.MustCompile(`(?m)^([ \t]*)` + regexp.QuoteMeta(errorDisabledPrefix) + `(error_log [^\r\n]*;)([ \t]*\r?)$`)

// nullDevice is where an error_log writes to write nothing.
func nullDevice() string {
	if runtime.GOOS == "windows" {
		return "nul"
	}
	return "/dev/null"
}

func isNullErrorLog(st *textedit.Statement) bool {
	if st.Name != "error_log" || len(st.Args) == 0 {
		return false
	}
	return st.Args[0] == "/dev/null" || strings.EqualFold(st.Args[0], "nul")
}

// serverErrorLog is whether one server writes error log files.
func serverErrorLog(content string, server *textedit.Statement) string {
	own := false
	for _, st := range server.Children {
		switch {
		case isNullErrorLog(st):
			return FileLogOff
		case st.Name == "error_log":
			own = true
		}
	}
	if own {
		return FileLogOwn
	}
	if server.HasBody() && strings.Contains(content[server.BodyStart:server.BodyEnd], errorDisabledPrefix) {
		return FileLogOff
	}
	return FileLogDefault
}

// ErrorLogOf is whether the servers of a site or stream file write error log
// files: one of the FileLog values.
func ErrorLogOf(content string) (string, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", err
	}
	servers := textedit.ServerBlocks(roots)
	if len(servers) == 0 {
		return "", ErrNoServerBlock
	}
	state := ""
	for _, server := range servers {
		s := serverErrorLog(content, server)
		if state != "" && s != state {
			return FileLogMixed, nil
		}
		state = s
	}
	return state, nil
}

// SetErrorLog stops or restores the error log files of every server of a site
// or stream file. Stopping keeps a person's own error_log lines as marked
// comments; restoring puts them back.
func SetErrorLog(content string, off bool) (string, bool, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", false, err
	}
	if len(textedit.ServerBlocks(roots)) == 0 {
		return "", false, ErrNoServerBlock
	}
	var updated string
	if off {
		updated, err = stopErrorLogs(content, textedit.ServerBlocks, false)
	} else {
		updated, err = restoreErrorLogs(content, textedit.ServerBlocks)
	}
	if err != nil {
		return "", false, err
	}
	return updated, updated != content, nil
}

// confBlocks are the stream and http blocks of nginx.conf that it has.
func confBlocks(roots []*textedit.Statement) []*textedit.Statement {
	var blocks []*textedit.Statement
	for _, name := range []string{"stream", "http"} {
		if b := topBlock(roots, name); b != nil {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

// SetConfErrorLog turns the error log files of every server that does not
// choose otherwise on or off in nginx.conf, in its http and stream blocks.
// The error_log of the main context stays: nginx writes its own start and
// stop there.
func SetConfErrorLog(content string, enabled bool) (string, bool, error) {
	var updated string
	var err error
	if enabled {
		updated, err = restoreErrorLogs(content, confBlocks)
	} else {
		updated, err = stopErrorLogs(content, confBlocks, true)
	}
	if err != nil {
		return "", false, err
	}
	return updated, updated != content, nil
}

// ConfErrorLogOf reports whether the http block of nginx.conf lets its servers
// write error log files.
func ConfErrorLogOf(content string) (bool, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return false, err
	}
	http := topBlock(roots, "http")
	if http == nil {
		return true, nil
	}
	for _, st := range http.Children {
		if isNullErrorLog(st) {
			return false, nil
		}
	}
	return true, nil
}

// stopErrorLogs keeps the error_log lines of each block as comments and gives
// the block a marked error_log to the null device, at the top of the block or
// after its listen and server_name.
func stopErrorLogs(content string, blocks func([]*textedit.Statement) []*textedit.Statement, top bool) (string, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", err
	}
	// From the last block to the first, so an edit moves no block still to
	// come; each block is found again in the edited text.
	for i := len(blocks(roots)) - 1; i >= 0; i-- {
		roots, err = textedit.Parse(content)
		if err != nil {
			return "", err
		}
		b := blocks(roots)[i]
		var spans []textedit.Span
		var texts []string
		hasNull := false
		for _, st := range b.Children {
			switch {
			case isNullErrorLog(st):
				hasNull = true
			case st.Name == "error_log":
				spans = append(spans, textedit.Span{Start: st.Start, End: st.End})
				texts = append(texts, errorDisabledPrefix+strings.Join(strings.Fields(content[st.Start:st.End]), " "))
			}
		}
		content = replaceSpans(content, spans, texts)
		if hasNull {
			continue
		}
		roots, err = textedit.Parse(content)
		if err != nil {
			return "", err
		}
		b = blocks(roots)[i]
		var anchor *textedit.Statement
		if !top {
			anchor = anchorOf(b)
		}
		content = textedit.InsertLines(content, b, false, anchor, []string{markerNoErrorFile, "error_log " + nullDevice() + ";"})
	}
	return content, nil
}

// restoreErrorLogs puts the kept error_log lines of each block back and takes
// out its error_log to the null device.
func restoreErrorLogs(content string, blocks func([]*textedit.Statement) []*textedit.Statement) (string, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", err
	}
	for i := len(blocks(roots)) - 1; i >= 0; i-- {
		roots, err = textedit.Parse(content)
		if err != nil {
			return "", err
		}
		b := blocks(roots)[i]
		var spans []textedit.Span
		for _, st := range b.Children {
			if isNullErrorLog(st) {
				spans = append(spans, withMarker(st, markerNoErrorFile))
			}
		}
		content = textedit.RemoveSpans(content, spans)

		roots, err = textedit.Parse(content)
		if err != nil {
			return "", err
		}
		b = blocks(roots)[i]
		if !b.HasBody() {
			continue
		}
		body := errorDisabledLine.ReplaceAllString(content[b.BodyStart:b.BodyEnd], "${1}${2}${3}")
		content = content[:b.BodyStart] + body + content[b.BodyEnd:]
	}
	return content, nil
}
