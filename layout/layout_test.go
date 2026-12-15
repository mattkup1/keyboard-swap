package layout

import "testing"

func TestConvert(t *testing.T) {
	cases := [][2]string{
		{"asdf", "שדגכ"},
		{"שדגכ", "asdf"},
		{"akuo vh", "שלום הי"},
		{"שלום", "akuo"},
		{"ASDF", "שדגכ"},
		{"hello world", "יקךךם 'םרךג"},
	}
	for _, c := range cases {
		if got := Convert(c[0]); got != c[1] {
			t.Errorf("Convert(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}
