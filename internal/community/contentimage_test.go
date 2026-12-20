package community

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAScreenshotIsReencodedAndHashed(t *testing.T) {
	t.Parallel()
	raw := append(testPNG(t, 4, 3), []byte("TRAILING-PAYLOAD")...)
	done, err := processImage(raw)
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if bytes.Contains(done.Blob.Bytes, []byte("TRAILING-PAYLOAD")) {
		t.Error("bytes after the image survived re-encoding")
	}
	if done.Image.Width != 4 || done.Image.Height != 3 || done.Blob.Mime != "image/png" || done.Image.Sha256 != done.Blob.Sha256 {
		t.Errorf("image = %+v blob mime %s", done.Image, done.Blob.Mime)
	}
	var j bytes.Buffer
	_ = jpeg.Encode(&j, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil)
	if got, err := processImage(j.Bytes()); err != nil || got.Blob.Mime != "image/jpeg" {
		t.Errorf("jpeg: %v %+v", err, got.Blob.Mime)
	}
}

func TestImagesThatAreNotScreenshotsAreRefused(t *testing.T) {
	t.Parallel()
	cases := map[string][]byte{
		"empty":  nil,
		"text":   []byte("<svg onload=alert(1)></svg>"),
		"gif":    []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"broken": append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 40)...),
	}
	for name, raw := range cases {
		if _, err := processImage(raw); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// Not parallel: it rewrites package caps that other image tests read.
func TestImageSizeAndPixelCapsHold(t *testing.T) {
	big := testPNG(t, 8, 8)
	saveBytes, savePixels := contentImageBytes, contentImagePixels
	defer func() { contentImageBytes, contentImagePixels = saveBytes, savePixels }()
	contentImageBytes = len(big) - 1
	if _, err := processImage(big); err == nil {
		t.Error("an oversized file was accepted")
	}
	contentImageBytes, contentImagePixels = saveBytes, 63
	if _, err := processImage(big); err == nil || !strings.Contains(err.Error(), "pixels") {
		t.Errorf("a 64 pixel image passed a 63 pixel cap: %v", err)
	}
}

func TestIngestStoresOnceAndRefusesTooMany(t *testing.T) {
	t.Parallel()
	store := NewMemoryContentStore(nil)
	pic := testPNG(t, 2, 2)
	fetch := func(context.Context, string) ([]byte, error) { return pic, nil }
	files := []modalFile{{URL: "https://cdn.discordapp.com/a.png"}, {URL: "https://cdn.discordapp.com/b.png"}}
	images, err := ingestImages(context.Background(), store, fetch, files)
	if err != nil || len(images) != 2 || images[0].Sha256 != images[1].Sha256 {
		t.Fatalf("images = %+v err = %v", images, err)
	}
	if blob, err := store.GetBlob(context.Background(), images[0].Sha256); err != nil || len(blob.Bytes) == 0 {
		t.Errorf("blob: %v", err)
	}
	if _, err := store.GetBlob(context.Background(), "missing"); !errors.Is(err, ErrContentNotFound) {
		t.Errorf("missing blob err = %v", err)
	}
	many := make([]modalFile, contentImagesPerEntry+1)
	if _, err := ingestImages(context.Background(), store, fetch, many); err == nil {
		t.Error("too many images were accepted")
	}
}

func TestOnlyDiscordsCDNIsFetched(t *testing.T) {
	t.Parallel()
	fetch := cdnImageFetcher(nil)
	for _, url := range []string{"http://cdn.discordapp.com/a.png", "https://example.com/a.png", "https://127.0.0.1/a.png", "https://cdn.discordapp.com.evil.test/a.png"} {
		if _, err := fetch(context.Background(), url); err == nil || !strings.Contains(err.Error(), "CDN") {
			t.Errorf("%s: %v", url, err)
		}
	}
}
