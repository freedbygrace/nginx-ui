package inspect

import (
	"context"
	"errors"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/model"
	"gorm.io/gorm"
)

// reinherit is the context key that makes an apply give the inspected
// servers of a file the logs nginx.conf gives them now, see SetConfFileLogging.
type reinherit struct{}

// ConfFileLog reports whether a server of the http block without access_log
// files of its own writes some, by what nginx.conf says.
func ConfFileLog() (bool, error) {
	inherited, err := inheritedLogs("http")
	return len(inherited) > 0, err
}

// SetConfFileLogging turns access log files on or off in nginx.conf for every
// server that does not choose otherwise, then gives the inspected ones the
// inherited logs that follow from it. nginx.conf is tested and put back when
// nginx rejects it.
func SetConfFileLogging(ctx context.Context, enabled bool) error {
	switching.Lock()
	defer switching.Unlock()

	entry := nginx.GetConfEntryPath()
	raw, err := nginx.ReadFile(entry)
	if err != nil {
		return err
	}
	updated, changed, err := SetConfFileLog(string(raw), enabled)
	if err != nil {
		return err
	}
	if changed {
		if err := config.CheckAndCreateHistory(entry, updated); err != nil {
			return err
		}
		var w config.GeneratedWriter
		if _, err := w.Apply(entry, []byte(updated)); err != nil {
			return err
		}
	}
	if enabled {
		if on, err := ConfFileLog(); err == nil && !on {
			return ErrFileLogOffElsewhere
		}
	}

	following := context.WithValue(ctx, reinherit{}, true)
	var errs []error
	for _, name := range inspectedNames("sites-available") {
		errs = append(errs, applySite(following, name, true))
	}
	for _, name := range inspectedNames("streams-available") {
		errs = append(errs, applyStream(following, name, true))
	}
	return errors.Join(errs...)
}

// SetSiteFileLog stops or restores the access log files of every server of a
// site, saved like the editor saves it: tested, put back on failure, reloaded.
func SetSiteFileLog(ctx context.Context, name string, off bool) error {
	return saveSite(ctx, name, off, fileLogOf)
}

// SetSiteErrorLog stops or restores the error log files of every server of a
// site.
func SetSiteErrorLog(ctx context.Context, name string, off bool) error {
	return saveSite(ctx, name, off, errorLogOf)
}

// SetStreamFileLog stops or restores the access log files of every server of
// a stream.
func SetStreamFileLog(ctx context.Context, name string, off bool) error {
	return saveStream(ctx, name, off, fileLogOf)
}

// SetStreamErrorLog stops or restores the error log files of every server of
// a stream.
func SetStreamErrorLog(ctx context.Context, name string, off bool) error {
	return saveStream(ctx, name, off, errorLogOf)
}

// fileEdit reads a site or stream file and returns it changed.
type fileEdit func(path, block string, off bool) (string, bool, error)

func saveSite(ctx context.Context, name string, off bool, edit fileEdit) error {
	path, err := site.ResolveAvailablePath(name)
	if err != nil {
		return err
	}
	if err := site.CheckManaged(name); err != nil {
		return err
	}
	var record model.Site
	if db := model.UseDB(); db != nil {
		err := db.Where("path = ?", path).First(&record).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	release := config.LockApply()
	defer release()
	updated, changed, err := edit(path, "http", off)
	if err != nil || !changed {
		return err
	}
	return site.SaveLocked(ctx, name, updated, true, record.NamespaceID, record.SyncNodeIDs, model.PostSyncActionReloadNginx)
}

func saveStream(ctx context.Context, name string, off bool, edit fileEdit) error {
	path, err := stream.ResolveAvailablePath(name)
	if err != nil {
		return err
	}
	var record model.Stream
	if db := model.UseDB(); db != nil {
		err := db.Where("path = ?", path).First(&record).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	updated, changed, err := edit(path, "stream", off)
	if err != nil || !changed {
		return err
	}
	return stream.Save(ctx, name, updated, true, record.SyncNodeIDs, model.PostSyncActionReloadNginx)
}

// fileLogOf reads a file and returns it with its log files stopped or
// restored.
func fileLogOf(path, block string, off bool) (string, bool, error) {
	raw, err := nginx.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	var inherited []string
	if !off {
		if inherited, err = inheritedLogs(block); err != nil {
			return "", false, err
		}
	}
	return SetFileLog(string(raw), off, inherited)
}

// errorLogOf reads a file and returns it with its error log files stopped or
// restored.
func errorLogOf(path, _ string, off bool) (string, bool, error) {
	raw, err := nginx.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	return SetErrorLog(string(raw), off)
}

// ConfErrorLog reports whether nginx.conf lets servers of the http block
// without an error_log of their own write error log files.
func ConfErrorLog() (bool, error) {
	raw, err := nginx.ReadFile(nginx.GetConfEntryPath())
	if err != nil {
		return false, err
	}
	return ConfErrorLogOf(string(raw))
}

// SetConfErrorLogging turns error log files on or off in nginx.conf for every
// server that does not choose otherwise. nginx.conf is tested and put back
// when nginx rejects it.
func SetConfErrorLogging(enabled bool) error {
	switching.Lock()
	defer switching.Unlock()

	entry := nginx.GetConfEntryPath()
	raw, err := nginx.ReadFile(entry)
	if err != nil {
		return err
	}
	updated, changed, err := SetConfErrorLog(string(raw), enabled)
	if err != nil || !changed {
		return err
	}
	if err := config.CheckAndCreateHistory(entry, updated); err != nil {
		return err
	}
	var w config.GeneratedWriter
	_, err = w.Apply(entry, []byte(updated))
	return err
}
