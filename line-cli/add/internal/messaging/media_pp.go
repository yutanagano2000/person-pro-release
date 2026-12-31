package messaging

// Added by Person Pro (not part of upstream LINE CLI).
//
// Sends photos and videos as native media in Letter Sealing chats, the way the
// LINE apps do. Upstream keeps encrypted images disabled because the full image
// and its preview would share one AES-CTR keystream. Photos avoid that here: the
// preview object is the very same ciphertext. A video's poster frame is encrypted
// with the video's key material, because LINE has only one key per message; that
// is what the LINE apps do too.

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"strconv"

	"github.com/kongesque/line-cli/internal/fault"
	"github.com/kongesque/line-cli/internal/session"
)

const (
	// MaxVideoBytes bounds a native video, which is held in memory while sending.
	MaxVideoBytes = 100 << 20
	photoPixels   = 2560 * 2560
	photoQuality  = 85
	posterSide    = 720
)

// PreparePhoto normalizes a photo like PrepareImage, but keeps it large enough to
// read site photos. Metadata such as GPS is dropped.
func PreparePhoto(ctx context.Context, file Attachment) (*PreparedImage, error) {
	prepared, err := PrepareImage(ctx, file)
	if err != nil {
		return nil, err
	}
	full, err := fitJPEG(ctx, file.Data, func(w, h float64) float64 { return math.Sqrt(photoPixels / (w * h)) })
	if err != nil {
		return nil, err
	}
	prepared.file.Data = full
	prepared.native = true
	return prepared, prepared.validate()
}

// PrepareVideo accepts an MP4 or MOV file, its poster frame, and its length.
func PrepareVideo(ctx context.Context, file, poster Attachment, durationMS int64) (*PreparedImage, error) {
	if len(file.Data) < 12 || string(file.Data[4:8]) != "ftyp" {
		return nil, fault.New("invalid_arguments", "validation", "video must be an MP4 or MOV file", nil)
	}
	if durationMS < 1 || durationMS > 24*60*60*1000 {
		return nil, fault.New("invalid_arguments", "validation", "video needs its length in milliseconds", nil)
	}
	still, err := PrepareImage(ctx, poster)
	if err != nil {
		return nil, err
	}
	if still.preview, err = fitJPEG(ctx, poster.Data, func(w, h float64) float64 { return posterSide / math.Max(w, h) }); err != nil {
		return nil, err
	}
	still.file, still.native, still.video, still.durationMS = file, true, true, durationMS
	return still, still.validate()
}

func fitJPEG(ctx context.Context, data []byte, fit func(w, h float64) float64) ([]byte, error) {
	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("could not decode complete image data")
	}
	orientation := 1
	if format == "jpeg" {
		orientation = jpegOrientation(data)
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if orientation >= 5 {
		w, h = h, w
	}
	scale := math.Min(1, fit(float64(w), float64(h)))
	return imageJPEG(ctx, src, orientation, max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale)), photoQuality)
}

// validate applies the video limit to videos and the ordinary limit otherwise.
func (p *PreparedImage) validate() error {
	if p.video && len(p.file.Data) <= MaxVideoBytes {
		return Attachment{Name: p.file.Name}.Validate()
	}
	if p.video {
		return attachmentTooLarge("validation", "video", int64(len(p.file.Data)), MaxVideoBytes, "")
	}
	return p.file.Validate()
}

// validateSend is Attachment.Validate with the limit of the medium being sent.
func validateSend(file *Attachment, media *PreparedImage) error {
	if media != nil {
		return media.validate()
	}
	return file.Validate()
}

// SendMediaContext sends a prepared photo or video once. In a chat without Letter
// Sealing a video is refused before anything is sent.
func (c *Client) SendMediaContext(ctx context.Context, chat string, media PreparedImage, options SendOptions) (*SendResult, error) {
	if !media.native || len(media.file.Data) == 0 || len(media.preview) == 0 {
		return nil, fault.New("invalid_arguments", "validation", "media must be prepared before sending", nil)
	}
	return c.send(ctx, chat, "", "", &media.file, nil, &media, options)
}

func plainVideoUnavailable() error {
	return fault.New("plain_video_unavailable", "preparation", "Native videos can be sent only in chats with Letter Sealing. Nothing was sent.\nTry --file to send the original video instead.", nil)
}

// encryptMedia encrypts like the LINE apps. For a video the tag covers the SHA-256
// of each 128 KiB ciphertext chunk, and those digests are returned as well.
func encryptMedia(data, material []byte, video bool) (sealed, digests []byte, err error) {
	if !video {
		sealed, err = encryptFileWithMaterial(data, material)
		return sealed, nil, err
	}
	block, macKey, counter, err := fileKeys(material)
	if err != nil {
		return nil, nil, err
	}
	sealed = make([]byte, len(data), len(data)+sha256.Size)
	cipher.NewCTR(block, counter).XORKeyStream(sealed, data)
	for rest := sealed; len(rest) > 0; {
		n := min(videoMACChunkBytes, len(rest))
		sum := sha256.Sum256(rest[:n])
		digests = append(digests, sum[:]...)
		rest = rest[n:]
	}
	mac := hmac.New(sha256.New, macKey)
	mac.Write(digests)
	return mac.Sum(sealed), digests, nil
}

// uploadMedia uploads the encrypted objects once each and returns the payload for
// the message. Nothing is visible in the chat until the message itself is sent.
func (c *Client) uploadMedia(ctx context.Context, media *PreparedImage, metadata map[string]string, op *fault.Mutation) ([]byte, error) {
	material := make([]byte, 32)
	if _, err := rand.Read(material); err != nil {
		return nil, err
	}
	defer clear(material)
	sid := "emi"
	if media.video {
		sid = "emv"
	}
	full, digests, err := encryptMedia(media.file.Data, material, media.video)
	if err != nil {
		return nil, err
	}
	var oid string
	if err := c.attempt(ctx, op, "attachment_upload", false, func(api session.API) (err error) {
		oid, err = api.UploadOBSWithSIDContext(ctx, full, sid)
		return
	}); err != nil {
		return nil, fmt.Errorf("media upload did not return success; an uploaded file may remain: %w", err)
	}
	if oid == "" {
		op.Steps[len(op.Steps)-1].Outcome = fault.Unknown
		return nil, errors.New("media upload returned no object ID")
	}
	preview := full
	if media.video {
		if preview, _, err = encryptMedia(media.preview, material, false); err != nil {
			return nil, err
		}
	}
	side := []struct {
		stage, suffix string
		data          []byte
	}{{"preview_upload", "__ud-preview", preview}}
	if media.video {
		side = append(side, struct {
			stage, suffix string
			data          []byte
		}{"hash_upload", "__ud-hash", digests})
	}
	for _, s := range side {
		if err := c.attempt(ctx, op, s.stage, false, func(api session.API) error {
			return api.UploadOBSWithOIDAndSIDContext(ctx, s.data, oid+s.suffix, sid)
		}); err != nil {
			return nil, fmt.Errorf("media preview upload did not return success; an uploaded file may remain: %w", err)
		}
	}
	metadata["OID"], metadata["SID"], metadata["FILE_SIZE"] = oid, sid, strconv.Itoa(len(media.file.Data))
	payload := map[string]string{"keyMaterial": base64.StdEncoding.EncodeToString(material)}
	if media.video {
		metadata["DURATION"] = strconv.FormatInt(media.durationMS, 10)
		metadata["e2eeMark"], metadata["contentType"] = "2", "2"
		payload["fileName"] = media.file.Name
	}
	return json.Marshal(payload)
}
