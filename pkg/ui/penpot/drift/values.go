package drift

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// comparable says whether two values of a token type can be judged at all. A brace in the design is an alias
// that was not replaced (an unknown one, or Token.resolved left out because it is too long) or an object such as a
// shadow; in the code it is a Sass or Less variable.
func comparable(kind, designed, coded string) bool {
	return kind != "typography" && !strings.Contains(designed+coded, "{") && !strings.Contains(coded, "var(")
}

// compare judges one design value against one code value, whatever notation each uses.
func compare(kind, designed, coded string) verdict {
	if !comparable(kind, designed, coded) {
		return unknown
	}
	d, c := canonical(designed), canonical(coded)
	if kind == "fontWeights" {
		return compareWeights(d, c)
	}
	switch {
	case d == c, kind == "fontFamilies" && strings.HasPrefix(c, d+","): // code may add fallback fonts
		return same
	case kind == "color" && !(fullHex.MatchString(d) && fullHex.MatchString(c)):
		return unknown // oklch(), hsl(), a named colour, a gradient
	}
	return differs
}

// weights are the numbers of the CSS font weights and their names, as Penpot takes them.
var weights = map[string]string{
	"100": "thin hairline", "200": "extralight ultralight", "300": "light", "400": "normal regular", "500": "medium",
	"600": "semibold demibold", "700": "bold", "800": "extrabold ultrabold", "900": "black heavy", "950": "extrablack ultrablack",
}

// compareWeights judges two canonical font weights. Penpot also takes "bold italic"; when only one side says italic
// the weights may agree, but the style is not known.
func compareWeights(designed, coded string) verdict {
	d, designItalic := weight(designed)
	c, codeItalic := weight(coded)
	switch {
	case d != c:
		return differs
	case designItalic != codeItalic:
		return unknown
	}
	return same
}

// weight is the number of a named weight, or the text as it is, and whether it is italic.
func weight(s string) (number string, italic bool) {
	s, italic = strings.CutSuffix(s, "italic")
	s = strings.NewReplacer(" ", "", "-", "", "_", "").Replace(s)
	for n, named := range weights {
		if slices.Contains(strings.Fields(named), s) {
			return n, italic
		}
	}
	return s, italic
}

var (
	fullHex  = regexp.MustCompile(`^#[0-9a-f]{8}$`)
	hexColor = regexp.MustCompile(`^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$`)
	rgbColor = regexp.MustCompile(`^rgba?\(\s*(\d{1,3})[\s,]+(\d{1,3})[\s,]+(\d{1,3})(?:\s*[,/]\s*([\d.]+)(%?))?\s*\)$`)
	comma    = regexp.MustCompile(`\s*,\s*`)
)

// canonical writes a value the same way whatever its notation: a colour as #rrggbbaa, a length or a calculation
// as a number of px, anything else as lower-case text without quotes.
func canonical(value string) string {
	s := strings.ToLower(strings.TrimSpace(value))
	s = strings.TrimSpace(strings.TrimSuffix(s, "!important"))
	if c, ok := color(s); ok {
		return c
	}
	if n, ok := number(s); ok {
		return n
	}
	s = strings.NewReplacer(`"`, "", `'`, "").Replace(s)
	return comma.ReplaceAllString(strings.Join(strings.Fields(s), " "), ",")
}

func color(s string) (string, bool) {
	if hexColor.MatchString(s) {
		digits := s[1:]
		if len(digits) < 6 {
			var b strings.Builder
			for _, r := range digits {
				b.WriteString(strings.Repeat(string(r), 2))
			}
			digits = b.String()
		}
		return "#" + (digits + "ff")[:8], true
	}
	m := rgbColor.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	out := "#"
	for _, channel := range m[1:4] {
		n, _ := strconv.Atoi(channel) // the expression allows digits only
		out += fmt.Sprintf("%02x", min(n, 255))
	}
	alpha := 1.0
	if m[4] != "" {
		alpha, _ = strconv.ParseFloat(m[4], 64)
	}
	if m[5] != "" {
		alpha /= 100
	}
	return out + fmt.Sprintf("%02x", int(math.Round(min(alpha, 1)*255))), true
}

var (
	units      = regexp.MustCompile(`(\d*\.?\d+)(px|rem|%)`)
	digits     = regexp.MustCompile(`\d*\.?\d+`)
	arithmetic = regexp.MustCompile(`^[\d.+\-*/()\s]+$`)
	inPx       = map[string]string{"px": "$1", "rem": "($1*16)", "%": "($1/100)"}
)

// maxArithmetic bounds the calculation that is evaluated, in bytes.
const maxArithmetic = 500

// number evaluates a length, a plain number or arithmetic on them. Penpot leaves `8 * 2` as it is written, and CSS
// writes calc(). A rem is 16 px, as in Penpot.
func number(s string) (string, bool) {
	s = strings.ReplaceAll(s, "calc(", "(")
	s = units.ReplaceAllStringFunc(s, func(length string) string {
		unit := units.FindStringSubmatch(length)[2]
		return units.ReplaceAllString(length, inPx[unit])
	})
	if len(s) > maxArithmetic || !arithmetic.MatchString(s) {
		return "", false
	}
	// Go's constant expressions are this arithmetic, once every number is a float: 7 / 2 would be 3.
	s = digits.ReplaceAllStringFunc(s, func(n string) string {
		if strings.Contains(n, ".") {
			return n
		}
		return n + ".0"
	})
	v, err := types.Eval(token.NewFileSet(), nil, token.NoPos, s)
	if err != nil {
		return "", false
	}
	f, _ := constant.Float64Val(v.Value)
	return strconv.FormatFloat(math.Round(f*1e4)/1e4, 'f', -1, 64), true
}
