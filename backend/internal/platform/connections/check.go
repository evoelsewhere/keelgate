package connections

import "time"

// CheckPart is one thing a check of a connection finds out about. Each stands for itself: a fault of one says
// nothing about another.
type CheckPart string

// The parts of a GitHub connection.
const (
	CheckApp          CheckPart = "app"
	CheckCommentToken CheckPart = "comment_token"
	CheckClock        CheckPart = "clock"
)

// CheckCode names a fault.
type CheckCode string

// The faults of a GitHub connection.
const (
	// FaultAppGone is an App or an installation that GitHub does not know.
	FaultAppGone      CheckCode = "app_gone"
	FaultAppSuspended CheckCode = "app_suspended"
	FaultKeyRefused   CheckCode = "key_refused"
	// FaultRightMissing is an installation with less than the permissions the connection declares.
	FaultRightMissing CheckCode = "right_missing"
	// FaultRefused is any other refusal, such as of an address the organization does not allow.
	FaultRefused       CheckCode = "refused"
	FaultTokenRefused  CheckCode = "token_refused"
	FaultTokenExpiring CheckCode = "token_expiring"
	FaultClockOff      CheckCode = "clock_off"
)

// CheckFault is a fault with what a person needs to know about it. It holds no credential and no text of the upstream.
type CheckFault struct {
	Code CheckCode `json:"code"`
	// Permissions are the missing ones of FaultRightMissing, such as "contents (write)".
	Permissions []string `json:"permissions,omitempty"`
	// Status is the HTTP status of FaultRefused.
	Status int `json:"status,omitempty"`
	// ExpiresAt is when the token of FaultTokenExpiring ends.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// ClockSeconds is how far this server's clock is ahead of the upstream's in FaultClockOff. Below zero it is behind.
	ClockSeconds int `json:"clock_seconds,omitempty"`
}

// CheckResult is what one use of a connection showed.
type CheckResult struct {
	// Parts has each part that the upstream gave an answer about, with its fault or nil. A part that is not in it
	// is not known: an outage, a timeout and a rate limit say nothing about the connection.
	Parts map[CheckPart]*CheckFault `json:"parts"`
	// RateLimited asks for more time before the next check, and for no check before RetryAt when it is set.
	RateLimited bool       `json:"rate_limited,omitempty"`
	RetryAt     *time.Time `json:"retry_at,omitempty"`
}
