package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// Her memory's backups (the user, 2026-11-30, a release blocker: everything she knows is one SQLite file, and a
// Raspberry Pi's card can fail). A copy of her log every day in backups/ beside it, the last keep of them kept; a
// restore asked for from her settings replaces her log at her next start, the replaced one kept aside.

const backupEvery = 24 * time.Hour

// backupDir is where her log's backups are kept: backups/ beside it.
func backupDir(logPath string) string { return filepath.Join(filepath.Dir(logPath), "backups") }

// Backup is one backup of her log, for her settings.
type Backup struct {
	Name string    `json:"name"`
	At   time.Time `json:"at"`
	Size int64     `json:"size"`
}

// listBackups: her log's backups, newest first.
func listBackups(logPath string) []Backup {
	es, _ := os.ReadDir(backupDir(logPath))
	var out []Backup
	for _, e := range es {
		n := e.Name()
		if !strings.HasPrefix(n, "nina-") || !strings.HasSuffix(n, ".db") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			out = append(out, Backup{Name: n, At: fi.ModTime(), Size: fi.Size()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// backupNow writes today's backup (nina-YYYYMMDD-HHMM.db) and prunes all but the newest keep.
func backupNow(L *nlog.Log, logPath string, keep int, now time.Time) (Backup, error) {
	dir := backupDir(logPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Backup{}, err
	}
	name := "nina-" + now.Format("20060102-1504") + ".db"
	if err := L.Backup(filepath.Join(dir, name)); err != nil {
		return Backup{}, err
	}
	for i, b := range listBackups(logPath) {
		if i >= keep {
			os.Remove(filepath.Join(dir, b.Name))
		}
	}
	fi, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		return Backup{}, err
	}
	return Backup{Name: name, At: fi.ModTime(), Size: fi.Size()}, nil
}

// runBackups backs her log up now if the newest backup is older than a day, then each day, until ctx ends.
func runBackups(ctx context.Context, L *nlog.Log, logPath string, keep int, done func(Backup, error)) {
	due := func() bool {
		bs := listBackups(logPath)
		return len(bs) == 0 || time.Since(bs[0].At) >= backupEvery
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if due() {
			done(backupNow(L, logPath, keep, time.Now()))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// askRestore: the backup name replaces her log at her next start (a marker beside the backups).
func askRestore(logPath, name string) error {
	for _, b := range listBackups(logPath) {
		if b.Name == name {
			return os.WriteFile(filepath.Join(backupDir(logPath), "restore"), []byte(name), 0o600)
		}
	}
	return fmt.Errorf("backup: no %q", name)
}

// restoreAsked, before her log opens: a backup asked for replaces it; the replaced log is kept aside
// (nina.db.before-restore-YYYYMMDD-HHMMSS). It returns the backup restored ("" none).
func restoreAsked(logPath string, now time.Time) (string, error) {
	mark := filepath.Join(backupDir(logPath), "restore")
	b, err := os.ReadFile(mark)
	if os.IsNotExist(err) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	name := strings.TrimSpace(string(b))
	src := filepath.Join(backupDir(logPath), filepath.Base(name))
	if _, err := os.Stat(src); err != nil {
		os.Remove(mark)
		return "", fmt.Errorf("restore %s: %w", name, err)
	}
	aside := logPath + ".before-restore-" + now.Format("20060102-150405")
	if _, err := os.Stat(logPath); err == nil {
		if err := os.Rename(logPath, aside); err != nil {
			return "", err
		}
	}
	for _, x := range []string{"-wal", "-shm"} { // the old log's journal is not the backup's
		if _, err := os.Stat(logPath + x); err == nil {
			os.Rename(logPath+x, aside+x)
		}
	}
	if err := copyFile(src, logPath); err != nil {
		return "", err
	}
	os.Remove(mark)
	return name, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst+".tmp", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(dst+".tmp", dst)
}

func backupKeep(c Config) int {
	if c.Backups.Keep == 0 {
		return 7
	}
	return c.Backups.Keep
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
