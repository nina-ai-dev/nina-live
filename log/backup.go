package log

import "os"

// Backup writes a consistent copy of the log to path: SQLite's own snapshot (VACUUM INTO), safe while she writes,
// into a temporary file renamed into place, so a backup that exists is whole.
func (l *Log) Backup(path string) error {
	tmp := path + ".tmp"
	os.Remove(tmp)
	if _, err := l.db.Exec(`VACUUM INTO ?`, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
