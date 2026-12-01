package agentproc

import "testing"

func TestProcessArgumentEnvironment(t *testing.T) {
	for _, tc := range []struct {
		data string
		argc int
		want string
	}{
		{"/bin/sh\x00\x00\x00sh\x00-c\x00CARREL_TERMINAL_ID=wrong\x00CARREL_TERMINAL_ID=right\x00", 3, "right"},
		{"/bin/sh\x00sh\x00\x00CARREL_TERMINAL_ID=right\x00", 2, "right"},
		{"/bin/sh\x00sh\x00CARREL_TERMINAL_ID=wrong\x00", 2, ""},
		{"/bin/sh\x00sh", 1, ""},
		{"/bin/sh", 1, ""},
	} {
		if got := processArgumentEnvironment([]byte(tc.data), tc.argc, "CARREL_TERMINAL_ID"); got != tc.want {
			t.Fatalf("%q: got %q, want %q", tc.data, got, tc.want)
		}
	}
}
