package contact

import "time"

// SetImportPollInterval sets how often resend_contact_import polls the
// import, for tests. Call it before any test runs (from TestMain).
func SetImportPollInterval(d time.Duration) { importPollInterval = d }

// SetImportTimeout sets how long resend_contact_import waits for an import,
// for tests, and returns the previous value to restore.
func SetImportTimeout(d time.Duration) time.Duration {
	old := importTimeout
	importTimeout = d
	return old
}
