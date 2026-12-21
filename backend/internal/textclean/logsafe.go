package textclean

import "strings"

// logEscaper escapes what could forge or hide a log line: the C0 control
// characters, DEL, the C1 control characters (U+0085 NEL among them) and
// the Unicode line and paragraph separators. The pairs are literals so
// that CodeQL's go/log-injection query recognises the replacer as a
// sanitizer.
var logEscaper = strings.NewReplacer(
	"\x00", `\x00`, "\x01", `\x01`, "\x02", `\x02`, "\x03", `\x03`,
	"\x04", `\x04`, "\x05", `\x05`, "\x06", `\x06`, "\x07", `\x07`,
	"\x08", `\x08`, "\t", `\t`, "\n", `\n`, "\x0b", `\x0b`,
	"\x0c", `\x0c`, "\r", `\r`, "\x0e", `\x0e`, "\x0f", `\x0f`,
	"\x10", `\x10`, "\x11", `\x11`, "\x12", `\x12`, "\x13", `\x13`,
	"\x14", `\x14`, "\x15", `\x15`, "\x16", `\x16`, "\x17", `\x17`,
	"\x18", `\x18`, "\x19", `\x19`, "\x1a", `\x1a`, "\x1b", `\x1b`,
	"\x1c", `\x1c`, "\x1d", `\x1d`, "\x1e", `\x1e`, "\x1f", `\x1f`,
	"\x7f", `\x7f`, "\u0080", `\u0080`, "\u0081", `\u0081`, "\u0082", `\u0082`,
	"\u0083", `\u0083`, "\u0084", `\u0084`, "\u0085", `\u0085`, "\u0086", `\u0086`,
	"\u0087", `\u0087`, "\u0088", `\u0088`, "\u0089", `\u0089`, "\u008a", `\u008a`,
	"\u008b", `\u008b`, "\u008c", `\u008c`, "\u008d", `\u008d`, "\u008e", `\u008e`,
	"\u008f", `\u008f`, "\u0090", `\u0090`, "\u0091", `\u0091`, "\u0092", `\u0092`,
	"\u0093", `\u0093`, "\u0094", `\u0094`, "\u0095", `\u0095`, "\u0096", `\u0096`,
	"\u0097", `\u0097`, "\u0098", `\u0098`, "\u0099", `\u0099`, "\u009a", `\u009a`,
	"\u009b", `\u009b`, "\u009c", `\u009c`, "\u009d", `\u009d`, "\u009e", `\u009e`,
	"\u009f", `\u009f`, "\u2028", `\u2028`, "\u2029", `\u2029`,
)

// LogSafe returns s with control characters and line separators escaped
// (`\n`, `\x1b`, `\u2028`), for text from remote servers on its way into
// the log: status lines, Go errors that quote a certificate or a URL.
// Everything else, invalid UTF-8 included, is left as it is.
func LogSafe(s string) string { return logEscaper.Replace(s) }
