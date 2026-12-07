package main

// Production responses and cache aliases contain only stable playback data.
// Diagnostic JSON keeps the full inspection on its separate request path.
func playbackTicket(r *inspection) *inspection {
	if r == nil {
		return nil
	}
	c := *r
	c.Episodes = nil
	c.Guest = nil
	c.Notes = []string{}
	c.Probe = nil
	if r.Guest != nil && r.State != "media_ready" {
		c.Guest = &guestDiagnostic{Message: r.Guest.Message, ErrorCode: r.Guest.ErrorCode}
	}
	return &c
}
