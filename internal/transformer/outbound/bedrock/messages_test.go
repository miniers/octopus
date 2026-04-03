package bedrock

import "testing"

func TestParseBedrockCredentialFields(t *testing.T) {
	access, secret, session, err := parseBedrockCredentialFields("AKIA|SECRET|TOKEN")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if access != "AKIA" || secret != "SECRET" || session != "TOKEN" {
		t.Fatalf("unexpected parsed credentials: %q %q %q", access, secret, session)
	}
}

func TestExtractRegionFromHost(t *testing.T) {
	region := extractRegionFromHost("bedrock-runtime.us-east-1.amazonaws.com")
	if region != "us-east-1" {
		t.Fatalf("unexpected region: %q", region)
	}
}
