package inspect

import (
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
)

// Whether the servers of a site or stream write access log files. Inspection
// does not need them: the syslog log is enough. A person who only reads the
// inspection pages can stop the files, for every server that does not choose
// otherwise from nginx.conf, or for a site or stream of its own.
const (
	// FileLogDefault is a server without an access_log file of its own: it
	// writes what nginx.conf gives it, nothing when that is off.
	FileLogDefault = "default"
	// FileLogOff is a server that writes no file whatever nginx.conf says.
	FileLogOff = "off"
	// FileLogOwn is a server with an access_log file of its own.
	FileLogOwn = "own"
	// FileLogMixed is a file whose servers differ.
	FileLogMixed = "mixed"
)

// Marks of the lines a change of the log files adds. They do not start with
// "nginx-ui inspect:", which marks what turning inspection off takes out.
const (
	// markerNoFile precedes an "access_log off" that stops the files of a
	// server, or of every server when it is in nginx.conf.
	markerNoFile = "# nginx-ui: no access log file"
	// disabledPrefix starts the comment that keeps an access_log of a
	// person's own while its server writes no file, to put it back later.
	disabledPrefix = "# nginx-ui log file off: "
)

// ErrFileLogOffElsewhere is returned when nginx.conf turns the files off in an
// included file, which the switch does not edit.
var ErrFileLogOffElsewhere = errors.New("inspect: access_log off is set in a file nginx.conf includes; remove it there")

// disabledLine matches a kept access_log, with its indent and line ending.
var disabledLine = regexp.MustCompile(`(?m)^([ \t]*)` + regexp.QuoteMeta(disabledPrefix) + `(access_log [^\r\n]*;)([ \t]*\r?)$`)

func isOff(st *textedit.Statement) bool {
	return st.Name == "access_log" && len(st.Args) == 1 && st.Args[0] == "off"
}

// isOwnFile reports whether st is an access_log file a person wrote: not the
// inspection log, not a copy of an inherited one and not "off".
func isOwnFile(st *textedit.Statement) bool {
	return st.Name == "access_log" && !isInspectLog(st) && !isOff(st) && !hasMarker(st, markerInherited)
}

// serverFileLog is whether one server writes access log files.
func serverFileLog(content string, server *textedit.Statement) string {
	own := false
	for _, st := range server.Children {
		switch {
		case isOff(st), isInspectLog(st) && hasMarker(st, markerOff):
			return FileLogOff
		case isOwnFile(st):
			own = true
		}
	}
	if own {
		return FileLogOwn
	}
	if server.HasBody() && strings.Contains(content[server.BodyStart:server.BodyEnd], disabledPrefix) {
		return FileLogOff
	}
	return FileLogDefault
}

// FileLogOf is whether the servers of a site or stream file write access log
// files: one of the FileLog values.
func FileLogOf(content string) (string, error) {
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
		s := serverFileLog(content, server)
		if state != "" && s != state {
			return FileLogMixed, nil
		}
		state = s
	}
	return state, nil
}

// replaceSpans puts each text in place of its span.
func replaceSpans(content string, spans []textedit.Span, texts []string) string {
	idx := make([]int, len(spans))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool { return spans[idx[a]].Start > spans[idx[b]].Start })
	for _, i := range idx {
		content = content[:spans[i].Start] + texts[i] + content[spans[i].End:]
	}
	return content
}

// withMarker is the span of a statement with the comment above it that
// starts with marker.
func withMarker(st *textedit.Statement, marker string) textedit.Span {
	start := st.Start
	for _, c := range st.Comments {
		if commentText(c.Text) == commentText(marker) && c.Start < start {
			start = c.Start
		}
	}
	return textedit.Span{Start: start, End: st.End}
}

// SetFileLog stops or restores the access log files of every server of a site
// or stream file and leaves its inspection as it is. Stopping keeps a
// person's own access_log lines as marked comments; restoring puts them back
// and gives an inspected server without one a copy of inherited, the logs it
// would inherit, as turning inspection on does.
func SetFileLog(content string, off bool, inherited []string) (string, bool, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", false, err
	}
	if len(textedit.ServerBlocks(roots)) == 0 {
		return "", false, ErrNoServerBlock
	}
	var updated string
	if off {
		updated, err = stopFiles(content)
	} else {
		updated, err = restoreFiles(content, inherited)
	}
	if err != nil {
		return "", false, err
	}
	return updated, updated != content, nil
}

func stopFiles(content string) (string, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", err
	}
	// First the own logs become comments and inherited copies go.
	var spans []textedit.Span
	var texts []string
	for _, server := range textedit.ServerBlocks(roots) {
		for _, st := range server.Children {
			switch {
			case isOwnFile(st):
				spans = append(spans, textedit.Span{Start: st.Start, End: st.End})
				texts = append(texts, disabledPrefix+strings.Join(strings.Fields(content[st.Start:st.End]), " "))
			case st.Name == "access_log" && hasMarker(st, markerInherited):
				spans = append(spans, withComments(st))
				texts = append(texts, "")
			}
		}
	}
	updated := content
	var removed []textedit.Span
	var replaced []textedit.Span
	var replacements []string
	for i, sp := range spans {
		if texts[i] == "" {
			removed = append(removed, sp)
		} else {
			replaced = append(replaced, sp)
			replacements = append(replacements, texts[i])
		}
	}
	// Replacements keep the line, removals take it: replace first, from
	// the end, then parse again for the removals.
	updated = replaceSpans(updated, replaced, replacements)
	if len(removed) > 0 {
		roots, err = textedit.Parse(updated)
		if err != nil {
			return "", err
		}
		removed = removed[:0]
		for _, server := range textedit.ServerBlocks(roots) {
			for _, st := range server.Children {
				if st.Name == "access_log" && hasMarker(st, markerInherited) {
					removed = append(removed, withComments(st))
				}
			}
		}
		updated = textedit.RemoveSpans(updated, removed)
	}

	// Then every server gets its "off": an inspected one marks its
	// inspection log, since "off" would cancel that too.
	roots, err = textedit.Parse(updated)
	if err != nil {
		return "", err
	}
	servers := textedit.ServerBlocks(roots)
	for i := len(servers) - 1; i >= 0; i-- {
		server := servers[i]
		var inspect *textedit.Statement
		hasOff := false
		for _, st := range server.Children {
			switch {
			case isOff(st):
				hasOff = true
			case isInspectLog(st) && inspect == nil:
				inspect = st
			}
		}
		switch {
		case hasOff:
		case inspect != nil:
			if !hasMarker(inspect, markerOff) {
				updated = insertAbove(updated, inspect, markerOff)
			}
		default:
			updated = textedit.InsertLines(updated, server, false, anchorOf(server), []string{markerNoFile, "access_log off;"})
		}
	}
	return updated, nil
}

func restoreFiles(content string, inherited []string) (string, error) {
	// The kept own logs come back first.
	updated := disabledLine.ReplaceAllString(content, "${1}${2}${3}")

	// Then "off" goes, and the mark that an inspection log replaced it.
	roots, err := textedit.Parse(updated)
	if err != nil {
		return "", err
	}
	var spans []textedit.Span
	for _, server := range textedit.ServerBlocks(roots) {
		for _, st := range server.Children {
			switch {
			case isOff(st):
				spans = append(spans, withMarker(st, markerNoFile))
			case isInspectLog(st):
				for _, c := range st.Comments {
					if commentText(c.Text) == commentText(markerOff) {
						spans = append(spans, textedit.Span{Start: c.Start, End: c.End})
					}
				}
			}
		}
	}
	updated = textedit.RemoveSpans(updated, spans)

	// Last, an inspected server without a file of its own gets the ones it
	// inherits, which its inspection log would otherwise cancel.
	if len(inherited) == 0 {
		return updated, nil
	}
	roots, err = textedit.Parse(updated)
	if err != nil {
		return "", err
	}
	servers := textedit.ServerBlocks(roots)
	for i := len(servers) - 1; i >= 0; i-- {
		var inspect *textedit.Statement
		files := false
		for _, st := range servers[i].Children {
			switch {
			case isInspectLog(st) && inspect == nil:
				inspect = st
			case st.Name == "access_log" && !isInspectLog(st):
				files = true
			}
		}
		if inspect == nil || files {
			continue
		}
		lines := make([]string, 0, 2*len(inherited))
		for _, log := range inherited {
			lines = append(lines, markerInherited, log)
		}
		updated = textedit.InsertBefore(updated, inspect, lines)
	}
	return updated, nil
}

// Reinherit gives the inspected servers of a file the inherited logs that
// nginx.conf gives them now, after the files were turned on or off there.
func Reinherit(content, directive string, inherited []string) (string, bool, error) {
	removed, _, err := ApplyToContent(content, directive, nil, false)
	if err != nil {
		return "", false, err
	}
	updated, _, err := ApplyToContent(removed, directive, inherited, true)
	if err != nil {
		return "", false, err
	}
	return updated, updated != content, nil
}

// SetConfFileLog turns the access log files of every server that does not
// choose otherwise on or off in nginx.conf, by an "access_log off" at the top
// of its http and stream blocks.
func SetConfFileLog(content string, enabled bool) (string, bool, error) {
	return setConfFileLogIn(content, enabled, "stream", "http")
}

// setConfFileLogIn is SetConfFileLog for the named top-level blocks only.
func setConfFileLogIn(content string, enabled bool, blocks ...string) (string, bool, error) {
	updated := content
	for _, block := range blocks {
		roots, err := textedit.Parse(updated)
		if err != nil {
			return "", false, err
		}
		b := topBlock(roots, block)
		if b == nil {
			continue
		}
		var offs []textedit.Span
		for _, st := range b.Children {
			if isOff(st) {
				offs = append(offs, withMarker(st, markerNoFile))
			}
		}
		switch {
		case enabled && len(offs) > 0:
			updated = textedit.RemoveSpans(updated, offs)
		case !enabled && len(offs) == 0:
			updated = textedit.InsertLines(updated, b, false, nil, []string{markerNoFile, "access_log off;"})
		}
	}
	return updated, updated != content, nil
}

// insertAbove puts line directly above the line st starts on, below the
// comments attached to st, with its indent and the file's line ending.
func insertAbove(content string, st *textedit.Statement, line string) string {
	lineStart := strings.LastIndexByte(content[:st.Start], '\n') + 1
	indent := content[lineStart:st.Start]
	if strings.TrimSpace(indent) != "" {
		// st shares its line with other text: keep the text, put it in front.
		indent = ""
		lineStart = st.Start
	}
	eol := "\n"
	if strings.Contains(content, "\r\n") {
		eol = "\r\n"
	}
	return content[:lineStart] + indent + line + eol + content[lineStart:]
}
