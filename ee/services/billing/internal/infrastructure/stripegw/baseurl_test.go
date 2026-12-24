package stripegw

import "testing"

func bandKey(band string) string {
	return "sk_" + band + "_abc123"
}

func TestBaseURLIsRefusedOnTheLiveBand(t *testing.T) {
	if _, err := New(Config{
		SecretKey: bandKey("live"),
		Band:      BandLive,
		BaseURL:   "http://127.0.0.1:9999",
	}); err == nil {
		t.Fatal("a live band with an API override must be refused at construction")
	}

	if _, err := New(Config{
		SecretKey: bandKey("test"),
		Band:      BandTest,
		BaseURL:   "http://127.0.0.1:9999",
	}); err != nil {
		t.Fatalf("a test band with an override must build: %v", err)
	}

	if _, err := New(Config{SecretKey: bandKey("live"), Band: BandLive}); err != nil {
		t.Fatalf("a live gateway without an override must still build: %v", err)
	}
}
