package main

import "testing"

func TestResolveLaunchRuntime(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name       string
		headless   bool
		configured bool
		explicit   bool
		want       bool
	}{
		{name: "interactive default", want: false},
		{name: "interactive explicit true", configured: true, explicit: true, want: true},
		{name: "headless default", headless: true, want: true},
		{name: "headless explicit false", headless: true, explicit: true, want: false},
		{name: "headless explicit true", headless: true, configured: true, explicit: true, want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := resolveLaunchRuntime(test.headless, test.configured, test.explicit); got != test.want {
				t.Fatalf("resolveLaunchRuntime() = %t, want %t", got, test.want)
			}
		})
	}
}
