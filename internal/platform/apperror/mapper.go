package apperror

import "errors"

func Map(err error) Entry {
	if err == nil {
		return Lookup(Success)
	}
	var app *Error
	if errors.As(err, &app) {
		return Lookup(app.Code)
	}
	return Lookup(InternalError)
}
