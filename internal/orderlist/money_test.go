package orderlist

import "testing"

func TestParseMoney(t *testing.T) {
	cases := []struct {
		in   string
		want Money
		bad  bool
	}{
		{"1250", 125000, false},
		{"1,250.5", 125050, false},
		{"₹ 1,23,456.78", 12345678, false},
		{"₱99.99", 9999, false},
		{".5", 50, false},
		{"", 0, false},
		{"1.234", 0, true},
		{"-5", 0, true},
		{"abc", 0, true},
		{"1.+5", 0, true},
		{"99999999999999999", 0, true},
	}
	for _, c := range cases {
		got, err := ParseMoney(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("ParseMoney(%q) = %d, want an error", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", c.in, got, err, c.want)
		}
	}
}

func TestParseRateAndString(t *testing.T) {
	for in, want := range map[string]Rate{"18": 1800, "18%": 1800, "2.5": 250, "12.00": 1200, "0": 0} {
		got, err := ParseRate(in)
		if err != nil || got != want {
			t.Errorf("ParseRate(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := ParseRate("101"); err == nil {
		t.Error("a rate over 100% should be refused")
	}
	for r, want := range map[Rate]string{1800: "18", 250: "2.5", 1250: "12.5", 0: "0", 5: "0.05"} {
		if got := r.String(); got != want {
			t.Errorf("Rate(%d).String() = %q, want %q", r, got, want)
		}
	}
}

func TestMulDivRoundHalfUp(t *testing.T) {
	cases := []struct{ a, b, d, want int64 }{
		{1050, 1800, 10000, 189}, // 189.0
		{1, 5000, 10000, 1},      // 0.5 rounds up
		{1, 4999, 10000, 0},
		{1000000000000000, 10000, 10000, 1000000000000000}, // would overflow int64 multiplied naively
	}
	for _, c := range cases {
		got, err := mulDivRound(c.a, c.b, c.d)
		if err != nil || got != c.want {
			t.Errorf("mulDivRound(%d,%d,%d) = %d, %v; want %d", c.a, c.b, c.d, got, err, c.want)
		}
	}
	if _, err := mulDivRound(-1, 1, 1); err == nil {
		t.Error("negative input should be refused")
	}
}

func TestFormatAmount(t *testing.T) {
	cases := []struct {
		m    Money
		mk   Market
		want string
	}{
		{12345678, India, "₹1,23,456.78"},
		{1234567890, India, "₹1,23,45,678.90"},
		{99900, India, "₹999.00"},
		{100000, India, "₹1,000.00"},
		{12345678, Philippines, "₱123,456.78"},
		{5, Philippines, "₱0.05"},
	}
	for _, c := range cases {
		if got := FormatAmount(c.m, c.mk); got != c.want {
			t.Errorf("FormatAmount(%d, %s) = %q, want %q", c.m, c.mk, got, c.want)
		}
	}
}
