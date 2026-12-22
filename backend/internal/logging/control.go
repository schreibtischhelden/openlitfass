package logging

import "strings"

// controlMark replaces a character that could forge or hide a log line.
const controlMark = "\ufffd"

// controlReplacer replaces the C0 control characters, DEL, the C1 control
// characters (U+0085 NEL among them) and the Unicode line and paragraph
// separators with U+FFFD. The handlers would escape them anyway; the pairs
// are literals so that CodeQL's go/log-injection query sees a sanitiser,
// which it does not for the slog handlers.
var controlReplacer = strings.NewReplacer(
	"\x00", controlMark, "\x01", controlMark, "\x02", controlMark, "\x03", controlMark,
	"\x04", controlMark, "\x05", controlMark, "\x06", controlMark, "\x07", controlMark,
	"\x08", controlMark, "\x09", controlMark, "\x0a", controlMark, "\x0b", controlMark,
	"\x0c", controlMark, "\x0d", controlMark, "\x0e", controlMark, "\x0f", controlMark,
	"\x10", controlMark, "\x11", controlMark, "\x12", controlMark, "\x13", controlMark,
	"\x14", controlMark, "\x15", controlMark, "\x16", controlMark, "\x17", controlMark,
	"\x18", controlMark, "\x19", controlMark, "\x1a", controlMark, "\x1b", controlMark,
	"\x1c", controlMark, "\x1d", controlMark, "\x1e", controlMark, "\x1f", controlMark,
	"\x7f", controlMark, "\u0080", controlMark, "\u0081", controlMark, "\u0082", controlMark,
	"\u0083", controlMark, "\u0084", controlMark, "\u0085", controlMark, "\u0086", controlMark,
	"\u0087", controlMark, "\u0088", controlMark, "\u0089", controlMark, "\u008a", controlMark,
	"\u008b", controlMark, "\u008c", controlMark, "\u008d", controlMark, "\u008e", controlMark,
	"\u008f", controlMark, "\u0090", controlMark, "\u0091", controlMark, "\u0092", controlMark,
	"\u0093", controlMark, "\u0094", controlMark, "\u0095", controlMark, "\u0096", controlMark,
	"\u0097", controlMark, "\u0098", controlMark, "\u0099", controlMark, "\u009a", controlMark,
	"\u009b", controlMark, "\u009c", controlMark, "\u009d", controlMark, "\u009e", controlMark,
	"\u009f", controlMark, "\u2028", controlMark, "\u2029", controlMark,
)
