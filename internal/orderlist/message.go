package orderlist

import (
	"fmt"
	"net/url"
	"strings"
)

// FormatAmount writes an amount the way the market reads it: Indian digit
// grouping for rupees (₹1,23,456.00), thousands for pesos (₱123,456.00).
func FormatAmount(m Money, market Market) string {
	s := m.String()
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	var parts []string
	if market == India && len(whole) > 3 {
		parts = append(parts, whole[len(whole)-3:])
		whole = whole[:len(whole)-3]
		for len(whole) > 2 {
			parts = append([]string{whole[len(whole)-2:]}, parts...)
			whole = whole[:len(whole)-2]
		}
		parts = append([]string{whole}, parts...)
	} else {
		for len(whole) > 3 {
			parts = append([]string{whole[len(whole)-3:]}, parts...)
			whole = whole[:len(whole)-3]
		}
		parts = append([]string{whole}, parts...)
	}
	out := market.Currency() + strings.Join(parts, ",") + "." + frac
	if neg {
		out = "-" + out
	}
	return out
}

// Confirmation is what the stockist sends the retailer when an order moves:
// a plain message for the WhatsApp Business app, a link that opens it, and
// the variables for a pre-approved template if the stockist sends through a
// WhatsApp Business Solution Provider instead.
type Confirmation struct {
	Text           string   `json:"text"`
	Link           string   `json:"link"` // wa.me click-to-chat; empty without a phone number
	Template       string   `json:"template"`
	TemplateParams []string `json:"templateParams"`
}

// TemplateBody is a suggested utility template. A business-initiated message
// through the WhatsApp Business Platform has to use a template the provider
// has approved; the stockist registers this wording (or their own) once.
const TemplateBody = "Hi {{1}}, your order {{2}} is {{3}}. {{4}} lines, total {{5}}. Reply here if anything is wrong."

// Confirm builds the confirmation for an order.
func Confirm(o Order, s Settings) Confirmation {
	m := s.Market
	var b strings.Builder
	fmt.Fprintf(&b, "*Order %s — %s*\n", o.Number, strings.ToUpper(string(o.Status)))
	fmt.Fprintf(&b, "%s\n%s\n\n", o.Retailer.Name, o.Created.Format("02 Jan 2006"))
	for i, l := range o.Lines {
		fmt.Fprintf(&b, "%d. %s — %d %s × %s = %s\n", i+1, l.Name, l.Qty, l.Unit,
			FormatAmount(l.UnitPrice, m), FormatAmount(l.Gross, m))
	}
	t := o.Totals
	fmt.Fprintf(&b, "\n%d lines, %d units\n", t.Lines, t.Units)
	if t.Discount > 0 {
		fmt.Fprintf(&b, "Trade discount: -%s\n", FormatAmount(t.Discount, m))
	}
	label := "Taxable value"
	if o.InclTax {
		label = "Taxable value (tax included in price)"
	}
	if o.Supply != NoTax {
		fmt.Fprintf(&b, "%s: %s\n", label, FormatAmount(t.Taxable, m))
	}
	switch o.Supply {
	case IntraState:
		fmt.Fprintf(&b, "CGST: %s  SGST: %s\n", FormatAmount(t.CGST, m), FormatAmount(t.SGST, m))
	case InterState:
		fmt.Fprintf(&b, "IGST: %s\n", FormatAmount(t.IGST, m))
	case VATSupply:
		fmt.Fprintf(&b, "VAT: %s\n", FormatAmount(t.VAT, m))
	}
	fmt.Fprintf(&b, "*Total: %s*\n", FormatAmount(t.Total, m))
	if s.Name != "" {
		fmt.Fprintf(&b, "\n— %s", s.Name)
		if s.Phone != "" {
			fmt.Fprintf(&b, ", %s", s.Phone)
		}
		b.WriteString("\n")
	}
	text := b.String()
	c := Confirmation{Text: text, Template: TemplateBody, TemplateParams: []string{
		o.Retailer.Name, o.Number, string(o.Status), fmt.Sprint(t.Lines), FormatAmount(t.Total, m)}}
	if n := WhatsAppNumber(o.Retailer.Phone, m); n != "" {
		c.Link = "https://wa.me/" + n + "?text=" + url.QueryEscape(text)
	}
	return c
}

// WhatsAppNumber turns a phone number as people type it into the
// international digits a wa.me link needs. A ten-digit Indian mobile gets
// 91; a Philippine 09XX XXX XXXX gets 63 in place of the 0. Anything already
// carrying its country code passes through. Returns "" if it cannot tell.
func WhatsAppNumber(phone string, m Market) string {
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, phone)
	switch {
	case m == India && len(d) == 10:
		return "91" + d
	case m == India && len(d) == 11 && d[0] == '0':
		return "91" + d[1:]
	case m == Philippines && len(d) == 11 && strings.HasPrefix(d, "09"):
		return "63" + d[1:]
	case m == Philippines && len(d) == 10 && d[0] == '9':
		return "63" + d
	case len(d) >= 11 && len(d) <= 15 && d[0] != '0':
		return d
	}
	return ""
}
