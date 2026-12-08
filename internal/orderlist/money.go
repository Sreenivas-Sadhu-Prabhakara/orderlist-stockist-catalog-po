// Package orderlist holds the rules of a stockist's order book: the catalog,
// the retailer accounts, the pricing of a purchase order down to its tax
// columns, the reading of a WhatsApp order message, and the life of an order
// from placed to dispatched. It does no I/O beyond what a caller hands it.
package orderlist

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Money is an amount in minor units: paise in India, centavos in the
// Philippines. Currency arithmetic never touches a binary float.
type Money int64

// MaxMoney bounds any single amount the tool will accept — ten thousand crore
// rupees or a hundred billion pesos, far beyond any stockist's purchase order,
// and small enough that no product of two accepted values overflows in the
// big-integer helpers.
const MaxMoney Money = 1_000_000_000_000_00

// ParseMoney reads "1250", "1,250.5" or "₹ 1,250.50" into minor units. More
// than two decimal places is refused rather than silently rounded.
func ParseMoney(raw string) (Money, error) {
	s := strings.TrimSpace(raw)
	for _, cut := range []string{"₹", "₱", "Rs.", "Rs", "PHP", "INR", "P "} {
		s = strings.TrimSpace(strings.TrimPrefix(s, cut))
	}
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative; prices and amounts cannot be", raw)
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimal places", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil || strings.ContainsAny(frac, "+-") {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if w > int64(MaxMoney)/100 {
		return 0, fmt.Errorf("%q is larger than this tool accepts", raw)
	}
	m := Money(w*100 + f)
	if m > MaxMoney {
		return 0, fmt.Errorf("%q is larger than this tool accepts", raw)
	}
	return m, nil
}

// String renders the amount with two decimals and Indian or plain grouping
// left to the interface: "1250.50".
func (m Money) String() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// Rate is a percentage in basis points: 1800 is 18%, 1200 is 12%, 250 is 2.5%.
type Rate int

// MaxRate is 100%. No tax or discount in this tool may exceed it.
const MaxRate Rate = 10000

// ParseRate reads "18", "18%", "2.5" into basis points. At most two decimals.
func ParseRate(raw string) (Rate, error) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if s == "" {
		return 0, nil
	}
	m, err := ParseMoney(s) // same shape: a non-negative number with ≤2 decimals
	if err != nil {
		return 0, fmt.Errorf("%q is not a percentage", raw)
	}
	if m > Money(MaxRate) {
		return 0, fmt.Errorf("%q is more than 100%%", raw)
	}
	return Rate(m), nil
}

// String renders a rate as a percentage without trailing zeros: "18", "2.5".
func (r Rate) String() string {
	s := Money(r).String()
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

var errNegative = errors.New("negative amount")

// mulDivRound returns a*b/d rounded half up, for non-negative a, b and a
// positive d. It works in big integers so no intermediate can overflow.
func mulDivRound(a, b, d int64) (int64, error) {
	if a < 0 || b < 0 || d <= 0 {
		return 0, errNegative
	}
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Mul(n, big.NewInt(2))
	n.Add(n, big.NewInt(d))
	n.Quo(n, new(big.Int).Mul(big.NewInt(d), big.NewInt(2)))
	if !n.IsInt64() {
		return 0, errors.New("amount too large")
	}
	return n.Int64(), nil
}

// percentOf is amount × rate, rounded half up to the minor unit.
func percentOf(amount Money, rate Rate) (Money, error) {
	v, err := mulDivRound(int64(amount), int64(rate), int64(MaxRate))
	return Money(v), err
}
