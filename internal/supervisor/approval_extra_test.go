package supervisor

import (
	"testing"
	"time"
)

func TestApprovalTokenMalformedForms(t *testing.T) {
	now := time.Now()
	if _, ok := approvalTokenExpiry("secret", Call{Method: "m", ApprovalToken: "no-dot"}, now); ok {
		t.Fatal("approvalTokenExpiry(no dot) ok = true, want false")
	}
	if _, ok := approvalTokenExpiry("secret", Call{Method: "m", ApprovalToken: "bad.signature"}, now); ok {
		t.Fatal("approvalTokenExpiry(non-numeric expiry) ok = true, want false")
	}
}
