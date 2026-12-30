package inspect

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// errorRoundTrip stops the error log files, checks the state, restores them
// and checks the file is as it was.
func errorRoundTrip(t *testing.T, conf string) string {
	t.Helper()
	off, changed, err := SetErrorLog(conf, true)
	require.NoError(t, err)
	require.True(t, changed)
	state, err := ErrorLogOf(off)
	require.NoError(t, err)
	assert.Equal(t, FileLogOff, state, off)
	_, changed, err = SetErrorLog(off, true)
	require.NoError(t, err)
	assert.False(t, changed, "stopping twice changes nothing")

	back, _, err := SetErrorLog(off, false)
	require.NoError(t, err)
	assert.Equal(t, conf, back)
	return off
}

func TestErrorLogPlainSite(t *testing.T) {
	conf := "server {\n    listen 80;\n    server_name a.test;\n    root /srv;\n}\n"
	state, err := ErrorLogOf(conf)
	require.NoError(t, err)
	assert.Equal(t, FileLogDefault, state)

	off := errorRoundTrip(t, conf)
	assert.Contains(t, off, "    server_name a.test;\n    "+markerNoErrorFile+"\n    error_log "+nullDevice()+";\n")
}

func TestErrorLogOwnLogsAreKept(t *testing.T) {
	conf := "server {\n    listen 80;\n    error_log /var/log/nginx/a.err warn;\n    error_log /var/log/nginx/b.err;\n    location / {\n        error_log /var/log/nginx/loc.err;\n    }\n}\n"
	state, err := ErrorLogOf(conf)
	require.NoError(t, err)
	assert.Equal(t, FileLogOwn, state)

	off := errorRoundTrip(t, conf)
	// Both lines of the server go, since every error_log of a level writes.
	assert.Contains(t, off, errorDisabledPrefix+"error_log /var/log/nginx/a.err warn;")
	assert.Contains(t, off, errorDisabledPrefix+"error_log /var/log/nginx/b.err;")
	// A location chooses for itself and is left alone.
	assert.Contains(t, off, "        error_log /var/log/nginx/loc.err;")
}

func TestErrorLogLeavesAccessLogsAlone(t *testing.T) {
	conf := "server {\n    listen 80;\n    access_log /var/log/nginx/a.log;\n}\n"
	off := errorRoundTrip(t, conf)
	state, err := FileLogOf(off)
	require.NoError(t, err)
	assert.Equal(t, FileLogOwn, state)

	// And the access log switch leaves the error logs alone.
	accessOff, _, err := SetFileLog(off, true, nil)
	require.NoError(t, err)
	state, err = ErrorLogOf(accessOff)
	require.NoError(t, err)
	assert.Equal(t, FileLogOff, state)
}

func TestErrorLogCRLF(t *testing.T) {
	conf := "server {\r\n    listen 80;\r\n    error_log /var/log/nginx/a.err;\r\n}\r\n"
	off := errorRoundTrip(t, conf)
	assert.NotContains(t, strings.ReplaceAll(off, "\r\n", ""), "\n")
}

func TestErrorLogMixed(t *testing.T) {
	conf := "server {\n    listen 80;\n}\nserver {\n    listen 81;\n    error_log /var/log/nginx/b.err;\n}\n"
	state, err := ErrorLogOf(conf)
	require.NoError(t, err)
	assert.Equal(t, FileLogMixed, state)
	errorRoundTrip(t, conf)
}

func TestSetConfErrorLog(t *testing.T) {
	conf := "error_log /var/log/nginx/error.log;\nhttp {\n    error_log /var/log/nginx/http.err;\n    include mime.types;\n}\nstream {\n    server {\n        listen 53;\n    }\n}\n"
	on, err := ConfErrorLogOf(conf)
	require.NoError(t, err)
	assert.True(t, on)

	off, changed, err := SetConfErrorLog(conf, false)
	require.NoError(t, err)
	require.True(t, changed)
	on, err = ConfErrorLogOf(off)
	require.NoError(t, err)
	assert.False(t, on)
	// The main context keeps its error log: nginx writes its start there.
	assert.True(t, strings.HasPrefix(off, "error_log /var/log/nginx/error.log;\n"))
	assert.Contains(t, off, "http {\n    "+markerNoErrorFile+"\n    error_log "+nullDevice()+";\n")
	assert.Contains(t, off, "stream {\n    "+markerNoErrorFile+"\n    error_log "+nullDevice()+";\n")
	assert.Contains(t, off, errorDisabledPrefix+"error_log /var/log/nginx/http.err;")
	// The servers of nginx.conf are not changed.
	assert.Contains(t, off, "    server {\n        listen 53;\n    }\n")

	_, changed, err = SetConfErrorLog(off, false)
	require.NoError(t, err)
	assert.False(t, changed)

	back, _, err := SetConfErrorLog(off, true)
	require.NoError(t, err)
	assert.Equal(t, conf, back)
}

func TestFirstInstallStopsAccessLogFiles(t *testing.T) {
	conf := "http {\n    include mime.types;\n}\nstream {\n}\n"
	updated, _, err := setConfFileLogIn(conf, false, "http")
	require.NoError(t, err)
	assert.Contains(t, updated, "http {\n    "+markerNoFile+"\n    access_log off;\n")
	assert.Contains(t, updated, "stream {\n}\n", "only the installed block changes")
}
