package inspect

import (
	"context"
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// applyRequest names the sites or streams to turn inspection on and off for.
type applyRequest struct {
	Add    []string `json:"add" binding:"max=500"`
	Remove []string `json:"remove" binding:"max=500"`
}

// applyResult is the outcome for one file.
type applyResult struct {
	Name    string `json:"name"`
	Action  string `json:"action"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

func listStates(dir string) gin.HandlerFunc {
	return func(c *gin.Context) {
		states, err := inspect.States(dir)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": states})
	}
}

// applyFiles turns inspection on and off one file at a time; each file is
// saved, tested and reloaded on its own, so one broken file does not hold
// back the others.
func applyFiles(apply func(ctx context.Context, name string, enable bool) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req applyRequest
		if !cosy.BindAndValid(c, &req) {
			return
		}
		if len(req.Add) == 0 && len(req.Remove) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"message": "at least one file to add or remove is required"})
			return
		}
		seen := map[string]bool{}
		results := []applyResult{}
		run := func(names []string, enable bool, action string) {
			for _, name := range names {
				if seen[name] {
					continue
				}
				seen[name] = true
				err := apply(c.Request.Context(), name, enable)
				res := applyResult{Name: name, Action: action, Success: err == nil}
				if err != nil {
					res.Error = err.Error()
				}
				results = append(results, res)
			}
		}
		run(req.Add, true, "add")
		run(req.Remove, false, "remove")
		c.JSON(http.StatusOK, gin.H{"results": results})
	}
}

// fileLogRequest names the sites or streams whose access log files stop or
// follow nginx.conf again.
type fileLogRequest struct {
	Names []string `json:"names" binding:"required,min=1,max=500"`
	Off   bool     `json:"off"`
	// Kind is the log to change: access, the default, or error.
	Kind string `json:"kind" binding:"omitempty,oneof=access error"`
}

// applyFileLog stops or restores the access or error log files one file at a
// time, like applyFiles.
func applyFileLog(access, errorLog func(ctx context.Context, name string, off bool) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req fileLogRequest
		if !cosy.BindAndValid(c, &req) {
			return
		}
		apply := access
		if req.Kind == "error" {
			apply = errorLog
		}
		action := "default"
		if req.Off {
			action = "off"
		}
		seen := map[string]bool{}
		results := []applyResult{}
		for _, name := range req.Names {
			if seen[name] {
				continue
			}
			seen[name] = true
			err := apply(c.Request.Context(), name, req.Off)
			res := applyResult{Name: name, Action: action, Success: err == nil}
			if err != nil {
				res.Error = err.Error()
			}
			results = append(results, res)
		}
		c.JSON(http.StatusOK, gin.H{"results": results})
	}
}

// confFileLog is whether servers without access log files of their own write
// the ones nginx.conf gives them.
type confFileLog struct {
	Enabled bool `json:"enabled"`
	// ErrorLogEnabled is the same for error log files.
	ErrorLogEnabled bool `json:"error_log_enabled"`
}

// confFileLogRequest turns one kind of log file on or off in nginx.conf.
type confFileLogRequest struct {
	Enabled bool `json:"enabled"`
	// Kind is the log to change: access, the default, or error.
	Kind string `json:"kind" binding:"omitempty,oneof=access error"`
}

// GetFileLog tells whether nginx.conf gives servers access and error log
// files.
func GetFileLog(c *gin.Context) {
	enabled, err := inspect.ConfFileLog()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	errorLog, err := inspect.ConfErrorLog()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, confFileLog{Enabled: enabled, ErrorLogEnabled: errorLog})
}

// SetFileLog turns access or error log files on or off in nginx.conf;
// inspected servers follow a change of the access log files.
func SetFileLog(c *gin.Context) {
	var req confFileLogRequest
	if !cosy.BindAndValid(c, &req) {
		return
	}
	var err error
	if req.Kind == "error" {
		err = inspect.SetConfErrorLogging(req.Enabled)
	} else {
		err = inspect.SetConfFileLogging(c.Request.Context(), req.Enabled)
	}
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	GetFileLog(c)
}
