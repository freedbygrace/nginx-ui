package inspect

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fileLogDirective() string { return AccessLogDirective("127.0.0.1:51400", HTTPFormatName) }

var fileLogInherited = []string{"access_log /var/log/nginx/access.log main;"}

// roundTrip stops the files, checks the state, restores them and checks the
// file is as it was.
func roundTrip(t *testing.T, conf string, inherited []string) string {
	t.Helper()
	off, changed, err := SetFileLog(conf, true, inherited)
	require.NoError(t, err)
	require.True(t, changed)
	state, err := FileLogOf(off)
	require.NoError(t, err)
	assert.Equal(t, FileLogOff, state, off)
	// Stopping twice changes nothing.
	_, changed, err = SetFileLog(off, true, inherited)
	require.NoError(t, err)
	assert.False(t, changed)

	back, _, err := SetFileLog(off, false, inherited)
	require.NoError(t, err)
	assert.Equal(t, conf, back)
	return off
}

func TestFileLogPlainSite(t *testing.T) {
	conf := "server {\n    listen 80;\n    server_name a.test;\n    root /srv;\n}\n"
	state, err := FileLogOf(conf)
	require.NoError(t, err)
	assert.Equal(t, FileLogDefault, state)

	off := roundTrip(t, conf, fileLogInherited)
	assert.Contains(t, off, "access_log off;")
}

func TestFileLogOwnLogIsKept(t *testing.T) {
	conf := "server {\n    listen 80;\n    access_log /var/log/nginx/a.log\n        main buffer=32k;\n    root /srv;\n}\n"
	state, err := FileLogOf(conf)
	require.NoError(t, err)
	assert.Equal(t, FileLogOwn, state)

	off, _, err := SetFileLog(conf, true, nil)
	require.NoError(t, err)
	assert.Contains(t, off, disabledPrefix+"access_log /var/log/nginx/a.log main buffer=32k;")
	back, _, err := SetFileLog(off, false, nil)
	require.NoError(t, err)
	// A directive over several lines comes back on one.
	assert.Equal(t, "server {\n    listen 80;\n    access_log /var/log/nginx/a.log main buffer=32k;\n    root /srv;\n}\n", back)
}

func TestFileLogInspectedSiteWithInheritedCopy(t *testing.T) {
	plain := "server {\n    listen 80;\n    server_name a.test;\n}\n"
	conf, _, err := ApplyToContent(plain, fileLogDirective(), fileLogInherited, true)
	require.NoError(t, err)
	require.Contains(t, conf, "/var/log/nginx/access.log")

	off := roundTrip(t, conf, fileLogInherited)
	assert.NotContains(t, off, "/var/log/nginx/access.log")
	assert.NotContains(t, off, "access_log off;", "off would cancel the inspection log")
	all, _, err := Inspected(off)
	require.NoError(t, err)
	assert.True(t, all)

	// Inspection off afterwards leaves a server that writes no file.
	removed, _, err := ApplyToContent(off, fileLogDirective(), nil, false)
	require.NoError(t, err)
	state, err := FileLogOf(removed)
	require.NoError(t, err)
	assert.Equal(t, FileLogOff, state)
}

func TestFileLogInspectedSiteWithOwnLog(t *testing.T) {
	plain := "server {\n    listen 80;\n    access_log /var/log/nginx/a.log main;\n}\n"
	conf, _, err := ApplyToContent(plain, fileLogDirective(), nil, true)
	require.NoError(t, err)

	off := roundTrip(t, conf, fileLogInherited)
	// Inspection off keeps the own log as a comment, to come back later.
	removed, _, err := ApplyToContent(off, fileLogDirective(), nil, false)
	require.NoError(t, err)
	assert.Contains(t, removed, disabledPrefix+"access_log /var/log/nginx/a.log main;")
	assert.Contains(t, removed, "access_log off;")
	back, _, err := SetFileLog(removed, false, fileLogInherited)
	require.NoError(t, err)
	assert.Equal(t, plain, back)
}

func TestFileLogCRLF(t *testing.T) {
	conf := strings.ReplaceAll("server {\n    listen 80;\n    access_log /var/log/a.log;\n}\n", "\n", "\r\n")
	off := roundTrip(t, conf, nil)
	assert.NotContains(t, strings.ReplaceAll(off, "\r\n", ""), "\n")
}

func TestFileLogMixed(t *testing.T) {
	conf := "server {\n    listen 80;\n}\nserver {\n    listen 81;\n    access_log off;\n}\n"
	state, err := FileLogOf(conf)
	require.NoError(t, err)
	assert.Equal(t, FileLogMixed, state)
}

func TestReinherit(t *testing.T) {
	plain := "server {\n    listen 80;\n}\n"
	conf, _, err := ApplyToContent(plain, fileLogDirective(), fileLogInherited, true)
	require.NoError(t, err)

	without, changed, err := Reinherit(conf, fileLogDirective(), nil)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.NotContains(t, without, "/var/log/nginx/access.log")
	all, _, err := Inspected(without)
	require.NoError(t, err)
	assert.True(t, all)

	with, _, err := Reinherit(without, fileLogDirective(), fileLogInherited)
	require.NoError(t, err)
	assert.Equal(t, conf, with)
}

func TestSetConfFileLog(t *testing.T) {
	conf := "user nginx;\nhttp {\n    access_log /var/log/nginx/access.log main;\n    include conf.d/*.conf;\n}\nstream {\n    server { listen 53 udp; }\n}\n"
	off, changed, err := SetConfFileLog(conf, false)
	require.NoError(t, err)
	assert.True(t, changed)
	inherited, err := Inherited(off, "http", nil, "/var/log/nginx/access.log")
	require.NoError(t, err)
	assert.Empty(t, inherited)
	assert.Equal(t, 2, strings.Count(off, "access_log off;"))

	_, changed, err = SetConfFileLog(off, false)
	require.NoError(t, err)
	assert.False(t, changed)

	on, _, err := SetConfFileLog(off, true)
	require.NoError(t, err)
	assert.Equal(t, conf, on)
}
