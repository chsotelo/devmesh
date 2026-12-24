package mesh

import "errors"

// ErrInvalid is returned when an argument does not pass validation. It never reaches "dm".
var ErrInvalid = errors.New("invalid argument")

// ErrTimeout is returned when the mesh did not answer in time.
var ErrTimeout = errors.New("the mesh did not answer in time")

// CommandError is a refusal or failure reported by devmesh itself, in words meant for the user.
type CommandError struct {
	Message string
}

func (e *CommandError) Error() string { return e.Message }
