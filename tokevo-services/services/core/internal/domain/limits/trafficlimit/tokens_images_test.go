package trafficlimit

import (
	"bytes"
	"mime/multipart"
	"testing"
)

func TestPlanImagesReservation_BoundsFromTheImageCount(t *testing.T) {
	body := []byte(`{"model":"openai/gpt-image-2","prompt":"a lighthouse at blue hour","n":2,"quality":"medium"}`)
	want := int64(len(body)) + 2*ImageOutputTokens("medium")
	for _, path := range []string{"/v1/images/generations", ImagesGenerationsPath, "/v1/images/edits", ImagesEditsPath} {
		if got := TokenReservationForDialect(path, body); got != want {
			t.Fatalf("%s: got %d want %d", path, got, want)
		}
	}
	if TokenReservation(body) != -1 {
		t.Fatal("the token-bound estimator must still refuse an image body; only the images dispatch bounds it")
	}
	one := []byte(`{"model":"m","prompt":"p"}`)
	if got := PlanImagesReservation(one, "").For(one); got != int64(len(one))+ImageOutputTokens("") {
		t.Fatalf("defaults: got %d", got)
	}
	if ImageOutputTokens("low") >= ImageOutputTokens("medium") || ImageOutputTokens("medium") >= ImageOutputTokens("high") || ImageOutputTokens("auto") != ImageOutputTokens("high") {
		t.Fatal("quality figures must be ordered, with auto reserving the high figure")
	}
	plan := PlanReservation("/v1/images/generations", body)
	if plan.For(body) != plan.For([]byte(`{"model":"gpt-image-2","prompt":"a lighthouse at blue hour","n":2,"quality":"medium"}`)) {
		t.Fatal("the images plan must give the same figure for the rewritten body")
	}
}

func TestPlanImagesReservation_RefusesWhatItCannotBound(t *testing.T) {
	for _, raw := range []string{`{"model":"m","n":0}`, `{"model":"m","n":"two"}`, `{"model":"m","n":129}`, `not json`, ``} {
		if got := PlanImagesReservation([]byte(raw), "").For([]byte(raw)); got != -1 {
			t.Fatalf("%q: got %d, want unbounded", raw, got)
		}
	}
}

func TestParseImageRequest_ReadsTheMultipartEditsForm(t *testing.T) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile("image[]", "in.png")
	_, _ = part.Write(bytes.Repeat([]byte{0xff}, 50_000))
	_ = w.WriteField("model", "openai/gpt-image-2")
	_ = w.WriteField("prompt", "replace the sky")
	_ = w.WriteField("n", "3")
	_ = w.WriteField("quality", "low")
	_ = w.Close()
	raw := buf.Bytes()

	req, ok := ParseMultipartImageRequest(raw, w.Boundary())
	if !ok || !req.Multipart || req.Model != "openai/gpt-image-2" || req.N != 3 || req.Quality != "low" || req.Prompt != "replace the sky" {
		t.Fatalf("parsed %+v ok=%v", req, ok)
	}
	if want := int64(len("openai/gpt-image-2") + len("replace the sky") + len("3") + len("low")); req.TextBytes != want {
		t.Fatalf("text bytes exclude the image: got %d want %d", req.TextBytes, want)
	}
	if got := PlanImagesReservation(raw, w.Boundary()).For(raw); got != req.TextBytes+3*ImageOutputTokens("low") {
		t.Fatalf("multipart reservation: got %d", got)
	}
	withPreamble := append([]byte("--decoy\r\nContent-Disposition: form-data; name=\"n\"\r\n\r\n99\r\n"), raw...)
	if got, ok := ParseMultipartImageRequest(withPreamble, w.Boundary()); !ok || got.N != 3 {
		t.Fatalf("preamble must be ignored under the header boundary: %+v ok=%v", got, ok)
	}
	if _, ok := ParseMultipartImageRequest(withPreamble, "decoy"); ok {
		t.Fatal("the body's own first line is not a boundary this layer honours")
	}
	if PlanImagesReservation(raw, "").For(raw) != -1 {
		t.Fatal("a multipart body without its header boundary is unbounded, never guessed from its first line")
	}
	if Estimator("/v1/images/edits") != "images" || Estimator("/v1/systemone") != "systemone" || Estimator("/v1/chat/completions") != "tokens" {
		t.Fatal("estimator names")
	}
}

func TestParseImageRequest_TakesTheLargestCountAndRefusesAmbiguousForms(t *testing.T) {
	req, ok := ParseImageRequest([]byte(`{"model":"m","prompt":"p","n":1,"N":10,"n":3}`))
	if !ok || req.N != 10 {
		t.Fatalf("duplicate/case-variant n: got %+v ok=%v, want the maximum 10", req, ok)
	}
	if req, ok := ParseImageRequest([]byte(`{"model":"m","prompt":"p","n":10,"n":"1"}`)); ok {
		t.Fatalf("a quoted n is unreadable, got %+v", req)
	}
	if req, ok := ParseImageRequest([]byte(`{"model":"m","prompt":"p","Stream":true,"MODEL":"x"}`)); !ok || req.Stream || req.Model != "m" {
		t.Fatalf("a differently cased key is unknown to the provider and must not be read, got %+v ok=%v", req, ok)
	}
	for _, body := range []string{`{"stream":true,"stream":false}`, `{"\u0073tream":true}`, `{"stream":"true"}`, `{"stream":1}`} {
		if req, ok := ParseImageRequest([]byte(body)); !ok || !req.Stream {
			t.Fatalf("%s may stream at the provider, got %+v ok=%v", body, req, ok)
		}
	}
	if req, _ := ParseImageRequest([]byte(`{"model":"m","stream":false}`)); req.Stream {
		t.Fatal("stream:false is not streaming")
	}
	if _, ok := ParseImageRequest([]byte(`{"model":"m"} trailing`)); ok {
		t.Fatal("trailing content is not a single JSON object")
	}

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("model", "openai/gpt-image-2")
	_ = w.WriteField("prompt", "p")
	_ = w.WriteField("n", "2")
	_ = w.WriteField("n", "4")
	_ = w.WriteField("stream", "true")
	_ = w.Close()
	req, ok = ParseMultipartImageRequest(buf.Bytes(), w.Boundary())
	if !ok || req.N != 4 || !req.Stream || req.Model != "openai/gpt-image-2" {
		t.Fatalf("multipart: got %+v ok=%v", req, ok)
	}

	buf.Reset()
	w = multipart.NewWriter(&buf)
	_ = w.WriteField("model", "openai/gpt-image-2")
	_ = w.WriteField("prompt", "p")
	_ = w.WriteField("model", "ghost")
	_ = w.Close()
	if req, ok := ParseMultipartImageRequest(buf.Bytes(), w.Boundary()); ok {
		t.Fatalf("two model parts must be refused, got %+v", req)
	}

	for _, dup := range []string{"prompt", "quality"} {
		buf.Reset()
		w = multipart.NewWriter(&buf)
		_ = w.WriteField("model", "openai/gpt-image-2")
		_ = w.WriteField(dup, "first")
		_ = w.WriteField(dup, "second")
		_ = w.Close()
		if req, ok := ParseMultipartImageRequest(buf.Bytes(), w.Boundary()); ok {
			t.Fatalf("two %s parts must be refused, got %+v", dup, req)
		}
	}
	buf.Reset()
	w = multipart.NewWriter(&buf)
	_ = w.WriteField("model", "openai/gpt-image-2")
	_ = w.WriteField("prompt", string(bytes.Repeat([]byte("p"), MaxMultipartTextBytes+1)))
	_ = w.Close()
	if req, ok := ParseMultipartImageRequest(buf.Bytes(), w.Boundary()); ok {
		t.Fatalf("an oversize prompt part must be refused, got N=%d text=%d", req.N, req.TextBytes)
	}
}
