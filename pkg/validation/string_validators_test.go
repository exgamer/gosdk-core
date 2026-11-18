package validation

import "testing"

func TestNormalizePhoneNumber(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "+7 (775)-557-70-41", want: "77755577041"},
		{in: "+77755577041", want: "77755577041"},
		{in: "87755577041", want: "77755577041"},
		{in: "8(775)557-70-41", want: "77755577041"},
		{in: " +7 775 557 70 41 ", want: "77755577041"},
		{in: "+996 (555) 123-45-67", want: "9965551234567"},
		{in: "", wantErr: true},
		{in: "123", wantErr: true},
		{in: "7755577041", wantErr: true},
		{in: "+77755577041 доб. 12", wantErr: true},
		{in: "abc77755577041999", wantErr: true},
		{in: "77755577041 77755577041", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := NormalizePhoneNumber(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("NormalizePhoneNumber(%q) = %q, want error", tc.in, got)
				}

				return
			}

			if err != nil || got != tc.want {
				t.Fatalf("NormalizePhoneNumber(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
			}
		})
	}
}
