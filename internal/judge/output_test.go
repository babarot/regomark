package judge

import "testing"

func TestTailBuffer(t *testing.T) {
	w := &tailBuffer{limit: 4}
	for _, tt := range []struct{ write, want string }{
		{"ab", "ab"}, {"cd", "abcd"}, {"e", "bcde"}, {"", "bcde"}, {"0123456789", "6789"},
	} {
		if n, err := w.Write([]byte(tt.write)); n != len(tt.write) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", tt.write, n, err)
		}
		if string(w.b) != tt.want {
			t.Errorf("after %q: %q, want %q", tt.write, w.b, tt.want)
		}
	}
}
