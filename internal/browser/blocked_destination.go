package browser

import (
	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/htmltext"
)

// isBlockedDestinationBody reports whether body is the egress refusal page.
//
// body is a full HTML document. Only a document whose visible text equals the
// refusal text matches; prose that merely mentions the phrase is not a refusal.
func isBlockedDestinationBody(body []byte) bool {
	return egress.IsBlockedDestinationText(htmltext.Plain(string(body)))
}
