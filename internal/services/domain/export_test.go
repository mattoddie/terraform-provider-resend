package domain

import "time"

// SetPollInterval sets how often resend_domain_verification polls the
// domain, for tests. Call it before any test runs (from TestMain).
func SetPollInterval(d time.Duration) { pollInterval = d }

// SetReverifyInterval sets how often resend_domain_verification asks Resend
// to verify the domain again while it waits, for tests. Call it before any
// test runs (from TestMain).
func SetReverifyInterval(d time.Duration) { reverifyInterval = d }
