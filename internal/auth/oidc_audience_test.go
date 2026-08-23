package auth

import "testing"

func TestAudienceAllowed(t *testing.T) {
	accepted := map[string]bool{"chatplatform-app": true, "extra-aud": true}

	cases := []struct {
		name string
		aud  []string
		azp  string
		want bool
	}{
		{"azp matches app", []string{"account"}, "chatplatform-app", true},
		{"aud contains app", []string{"account", "chatplatform-app"}, "", true},
		{"extra accepted aud", []string{"extra-aud"}, "", true},
		{"other client azp rejected", []string{"account"}, "some-other-client", false},
		{"unrelated aud rejected", []string{"account", "other-service"}, "", false},
		{"empty token rejected", nil, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := audienceAllowed(c.aud, c.azp, accepted); got != c.want {
				t.Errorf("audienceAllowed(%v, %q) = %v, want %v", c.aud, c.azp, got, c.want)
			}
		})
	}

	t.Run("empty accepted set fails closed", func(t *testing.T) {
		if audienceAllowed([]string{"anything"}, "anything", map[string]bool{}) {
			t.Error("must fail closed when no audiences are configured")
		}
	})
}
