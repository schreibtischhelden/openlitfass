package openinghours

import (
	"errors"
	"fmt"
	"strconv"
	"unicode"
)

type tokKind int

const (
	tWord tokKind = iota
	tNum
	tTime
	tDash
	tComma
	tComment
	t247
	tOther
)

type token struct {
	kind tokKind
	text string
	n    int // tNum: value; tTime: minutes
}

//nolint:funlen,gocognit // accepted: over the size or complexity limit, split when next changed
//revive:disable:max-control-nesting accepted: nested too deeply, reduced when next changed
func tokenize(s string) ([]token, error) {
	var out []token
	r := []rune(s)
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '"':
			j := i + 1
			for j < len(r) && r[j] != '"' {
				j++
			}
			if j == len(r) {
				return nil, errors.New("comment without closing quote")
			}
			out = append(out, token{kind: tComment, text: string(r[i+1 : j])})
			i = j + 1
		case c == '-' || c == '–' || c == '—':
			out = append(out, token{kind: tDash, text: "-"})
			i++
		case c == ',':
			out = append(out, token{kind: tComma, text: ","})
			i++
		case unicode.IsLetter(c):
			j := i
			for j < len(r) && unicode.IsLetter(r[j]) {
				j++
			}
			out = append(out, token{kind: tWord, text: string(r[i:j])})
			i = j
		case c >= '0' && c <= '9':
			j := i
			for j < len(r) && r[j] >= '0' && r[j] <= '9' {
				j++
			}
			num := string(r[i:j])
			if num == "24" && j+1 < len(r) && r[j] == '/' && r[j+1] == '7' {
				out = append(out, token{kind: t247, text: "24/7"})
				i = j + 2
				continue
			}
			if j < len(r) && r[j] == ':' {
				k := j + 1
				for k < len(r) && r[k] >= '0' && r[k] <= '9' {
					k++
				}
				h, _ := strconv.Atoi(num)
				m, _ := strconv.Atoi(string(r[j+1 : k]))
				if len(num) > 2 || k-j-1 != 2 || h > 24 || m > 59 || (h == 24 && m != 0) {
					return nil, fmt.Errorf("invalid time %q", string(r[i:k]))
				}
				out = append(out, token{kind: tTime, text: string(r[i:k]), n: h*60 + m})
				i = k
				continue
			}
			if len(num) > 4 {
				return nil, fmt.Errorf("invalid number %q", num)
			}
			n, _ := strconv.Atoi(num)
			out = append(out, token{kind: tNum, text: num, n: n})
			i = j
		default:
			out = append(out, token{kind: tOther, text: string(c)})
			i++
		}
	}
	return out, nil
}

//revive:enable:max-control-nesting
