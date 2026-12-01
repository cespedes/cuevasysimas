package people

import "time"

// SetClock gives the service a clock, for the tests that make time pass.
func SetClock(s *Service, now func() time.Time) { s.now = now }
