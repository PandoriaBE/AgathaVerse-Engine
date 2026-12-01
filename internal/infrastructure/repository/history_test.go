package repository

import (
	"errors"
	"micro_anime/internal/platform/apperror"
	"testing"
)

func TestDatabaseClassificationPreservesApplicationErrors(t *testing.T) {
	if dbError(nil) != nil {
		t.Fatal("nil")
	}
	for _, tc := range []struct {
		err  error
		want apperror.Code
	}{{errors.New("driver private"), apperror.DatabaseUnavailable}, {apperror.New(apperror.AuthenticationFailed, nil), apperror.AuthenticationFailed}} {
		if got := apperror.Map(dbError(tc.err)).Code; got != tc.want {
			t.Fatal(got)
		}
	}
}
