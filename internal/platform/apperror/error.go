package apperror

type Error struct {
	Code  Code
	Cause error
}

func New(code Code, cause error) *Error { return &Error{Code: code, Cause: cause} }
func (e *Error) Error() string {
	if e.Cause != nil {
		return string(e.Code) + ": " + e.Cause.Error()
	}
	return string(e.Code)
}
func (e *Error) Unwrap() error        { return e.Cause }
func (e *Error) Is(target error) bool { t, ok := target.(*Error); return ok && e.Code == t.Code }
