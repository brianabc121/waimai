package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// platformSignIn signs a platform account in with its second step: the code
// comes back while OTP_DEV_ECHO is on (testApp has it).
func platformSignIn(t *testing.T, name, password string) *app.User {
	t.Helper()
	ctx := context.Background()
	s, err := testApp.SignInTo(ctx, name, password, app.EntryAdmin)
	noErr(t, err)
	if s.Step == "" || s.DevCode == "" {
		t.Fatalf("a platform sign-in without a second step: %+v", s)
	}
	s, err = testApp.SignInCode(ctx, s.Ticket, s.DevCode)
	noErr(t, err)
	return s.User
}
