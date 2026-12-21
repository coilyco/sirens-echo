package community

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"

	"github.com/bwmarrin/discordgo"
)

// Screenshots come from Discord's CDN only, sniffed by bytes, bounded, and
// re-encoded. PNG and JPEG only: WebP needs golang.org/x/image.

// processedImage is an image ready to store.
type processedImage struct {
	Image ContentImage
	Blob  ContentBlob
}

// processImage validates and re-encodes raw upload bytes.
func processImage(raw []byte) (processedImage, error) {
	if len(raw) == 0 || len(raw) > contentImageBytes {
		return processedImage{}, fmt.Errorf("an image must be 1 to %d bytes", contentImageBytes)
	}
	mime := http.DetectContentType(raw)
	if mime != "image/png" && mime != "image/jpeg" {
		return processedImage{}, fmt.Errorf("only PNG and JPEG screenshots are accepted, not %s", mime)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return processedImage{}, fmt.Errorf("that image could not be read")
	}
	if config.Width < 1 || config.Height < 1 || config.Width*config.Height > contentImagePixels {
		return processedImage{}, fmt.Errorf("an image may hold at most %d pixels", contentImagePixels)
	}
	decoded, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return processedImage{}, fmt.Errorf("that image could not be read")
	}
	var encoded bytes.Buffer
	if mime == "image/png" {
		err = png.Encode(&encoded, decoded)
	} else {
		err = jpeg.Encode(&encoded, decoded, &jpeg.Options{Quality: 90})
	}
	if err != nil {
		return processedImage{}, fmt.Errorf("that image could not be re-encoded")
	}
	if encoded.Len() > contentImageBytes {
		return processedImage{}, fmt.Errorf("that image is over %d bytes once cleaned", contentImageBytes)
	}
	sum := sha256.Sum256(encoded.Bytes())
	hash := hex.EncodeToString(sum[:])
	return processedImage{
		Image: ContentImage{Key: hash, Sha256: hash, Width: config.Width, Height: config.Height},
		Blob:  ContentBlob{Sha256: hash, Mime: mime, Bytes: encoded.Bytes()},
	}, nil
}

// imageFetcher downloads one upload. The default reads Discord's CDN only.
type imageFetcher func(ctx context.Context, url string) ([]byte, error)

func cdnImageFetcher(client *http.Client) imageFetcher {
	return func(ctx context.Context, url string) ([]byte, error) {
		if !permittedAttachmentURL(url) {
			return nil, fmt.Errorf("that image is not on Discord's CDN")
		}
		ctx, cancel := context.WithTimeout(ctx, contentImageFetchTimeout)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		response, err := client.Do(request)
		if err != nil {
			return nil, fmt.Errorf("that image could not be downloaded")
		}
		defer func() { _ = response.Body.Close() }()
		if response.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("that image could not be downloaded")
		}
		// One byte past the cap, so an oversized file is refused whole.
		return io.ReadAll(io.LimitReader(response.Body, int64(contentImageBytes)+1))
	}
}

// withinBlobBudget refuses a picture that would push the stored total over its
// cap. A picture already stored costs nothing, since a put of it changes nothing.
func withinBlobBudget(ctx context.Context, store ContentStore, blob ContentBlob) error {
	if _, err := store.GetBlob(ctx, blob.Sha256); err == nil {
		return nil
	}
	total, err := store.BlobBytes(ctx)
	if err != nil {
		return fmt.Errorf("a screenshot could not be stored")
	}
	if total+len(blob.Bytes) > contentBlobTotalBytes {
		return fmt.Errorf("the screenshot store is full, ask staff")
	}
	return nil
}

// ingestImages fetches, processes, and stores up to the per-entry cap.
func ingestImages(ctx context.Context, store ContentStore, fetch imageFetcher, files []modalFile) ([]ContentImage, error) {
	if len(files) > contentImagesPerEntry {
		return nil, fmt.Errorf("at most %d screenshots per entry", contentImagesPerEntry)
	}
	images := make([]ContentImage, 0, len(files))
	for _, file := range files {
		raw, err := fetch(ctx, file.URL)
		if err != nil {
			return nil, err
		}
		done, err := processImage(raw)
		if err != nil {
			return nil, err
		}
		if err := withinBlobBudget(ctx, store, done.Blob); err != nil {
			return nil, err
		}
		if err := store.PutBlob(ctx, done.Blob); err != nil {
			return nil, fmt.Errorf("a screenshot could not be stored")
		}
		images = append(images, done.Image)
	}
	return images, nil
}

// attachPictures puts each entry's first screenshot on its card, embeds[i] for
// entries[i]. An unreadable picture is left off and the card still shows.
func attachPictures(ctx context.Context, store ContentStore, entries []ContentEntry, embeds []*discordgo.MessageEmbed) []*discordgo.File {
	var files []*discordgo.File
	seen := map[string]bool{}
	for i, entry := range entries {
		if len(entry.Images) == 0 || i >= len(embeds) || embeds[i].Image != nil {
			continue
		}
		blob, err := store.GetBlob(ctx, entry.Images[0].Sha256)
		if err != nil {
			continue
		}
		ext := ".png"
		if blob.Mime == "image/jpeg" {
			ext = ".jpg"
		}
		name := blob.Sha256[:min(16, len(blob.Sha256))] + ext
		embeds[i].Image = &discordgo.MessageEmbedImage{URL: "attachment://" + name}
		if !seen[name] {
			seen[name] = true
			files = append(files, &discordgo.File{Name: name, ContentType: blob.Mime, Reader: bytes.NewReader(blob.Bytes)})
		}
	}
	return files
}
