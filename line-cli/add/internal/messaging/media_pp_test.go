package messaging

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"testing"

	"github.com/kongesque/line-cli/internal/fault"
	"github.com/kongesque/line-cli/internal/session"
	"github.com/kongesque/line-cli/pkg/line"
)

type mediaAPI struct {
	*fakeAPI
	flow    int
	objects map[string][]byte
	order   []string
	fail    string
}

func (f *mediaAPI) DetermineMediaMessageFlowContext(context.Context, string) (*line.MediaMessageFlowResponse, error) {
	return &line.MediaMessageFlowResponse{FlowMap: map[string]int{"1": f.flow, "2": f.flow}}, nil
}

func (f *mediaAPI) put(name string, data []byte) error {
	f.order = append(f.order, name)
	f.objects[name] = bytes.Clone(data)
	if name == f.fail {
		return errors.New("private server body")
	}
	return nil
}

func (f *mediaAPI) UploadOBSWithSIDContext(_ context.Context, data []byte, sid string) (string, error) {
	return "object", f.put(sid+"/object", data)
}

func (f *mediaAPI) UploadOBSWithOIDAndSIDContext(_ context.Context, data []byte, oid, sid string) error {
	return f.put(sid+"/"+oid, data)
}

func (f *mediaAPI) UploadOBSPlainContext(_ context.Context, data []byte, _, kind string) error {
	return f.put("plain/"+kind, data)
}

func (f *mediaAPI) SendMessageContext(_ context.Context, seq int64, msg *line.Message) (*line.Message, error) {
	return f.fakeAPI.SendMessage(seq, msg)
}

func mediaJPEG(t *testing.T, w, h int) Attachment {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return Attachment{Name: "site.jpg", Data: b.Bytes()}
}

func mediaFixtures(t *testing.T) (photo, video *PreparedImage) {
	t.Helper()
	photo, err := PreparePhoto(context.Background(), mediaJPEG(t, 80, 40))
	if err != nil {
		t.Fatal(err)
	}
	movie := append([]byte("\x00\x00\x00\x18ftypmp42"), bytes.Repeat([]byte("0123456789abcdef"), 3*videoMACChunkBytes/16)...)
	video, err = PrepareVideo(context.Background(), Attachment{Name: "site.mp4", Data: movie}, mediaJPEG(t, 1600, 900), 3210)
	if err != nil {
		t.Fatal(err)
	}
	return photo, video
}

func TestMediaSend(t *testing.T) {
	photo, video := mediaFixtures(t)
	for _, chat := range []string{"u-peer", "c-group"} {
		for name, media := range map[string]*PreparedImage{"photo": photo, "video": video} {
			t.Run(chat+"/"+name, func(t *testing.T) {
				c, f, crypto, _ := setup(t, false)
				api := &mediaAPI{fakeAPI: f, flow: 2, objects: map[string][]byte{}}
				raw := &fileCrypto{fakeCrypto: crypto}
				c.crypto = raw
				c.Session.NewClient = func(string) session.API { return api }
				f.group = &line.E2EEGroupSharedKey{GroupKeyID: 33, Creator: "u-self", CreatorKeyID: 11, ReceiverKeyID: 11, EncryptedSharedKey: "wrapped"}
				result, err := c.SendMediaContext(context.Background(), chat, *media, SendOptions{})
				if err != nil || !result.Encrypted || f.sends != 1 {
					t.Fatal("media was not sent once", err)
				}
				sid, kind := "emi", 1
				if media.video {
					sid, kind = "emv", 2
				}
				meta := f.sent.ContentMetadata
				if f.sent.ContentType != kind || meta["SID"] != sid || meta["OID"] != "object" || meta["keyMaterial"] != "" || meta["FILE_NAME"] != "" {
					t.Fatal("wrong message envelope", f.sent.ContentType, meta)
				}
				var payload map[string]string
				if err := json.Unmarshal(raw.payloadSent, &payload); err != nil {
					t.Fatal(err)
				}
				full := api.objects[sid+"/object"]
				plain, err := decryptAttachment(full, payload["keyMaterial"], media.video)
				if err != nil || !bytes.Equal(plain, media.file.Data) {
					t.Fatal("recipient cannot open the media", err)
				}
				preview := api.objects[sid+"/object__ud-preview"]
				if !media.video {
					// One keystream must never cover two different plaintexts.
					if !bytes.Equal(preview, full) || len(api.order) != 2 {
						t.Fatal("photo preview is not the same object")
					}
					return
				}
				if still, err := decryptAttachment(preview, payload["keyMaterial"], false); err != nil || !bytes.Equal(still, media.preview) {
					t.Fatal("recipient cannot open the poster", err)
				}
				first := sha256.Sum256(full[:videoMACChunkBytes])
				if digests := api.objects["emv/object__ud-hash"]; len(digests) != 4*sha256.Size || !bytes.Equal(digests[:sha256.Size], first[:]) {
					t.Fatal("wrong chunk digests")
				}
				if meta["DURATION"] != "3210" {
					t.Fatal("video length lost")
				}
			})
		}
	}
}

func TestMediaUploadFailureSendsNothing(t *testing.T) {
	_, video := mediaFixtures(t)
	for _, stage := range []string{"emv/object", "emv/object__ud-preview", "emv/object__ud-hash"} {
		c, f, crypto, _ := setup(t, false)
		api := &mediaAPI{fakeAPI: f, flow: 2, objects: map[string][]byte{}, fail: stage}
		c.crypto = &fileCrypto{fakeCrypto: crypto}
		c.Session.NewClient = func(string) session.API { return api }
		f.group = &line.E2EEGroupSharedKey{GroupKeyID: 33, Creator: "u-self", CreatorKeyID: 11, ReceiverKeyID: 11, EncryptedSharedKey: "wrapped"}
		_, err := c.SendMediaContext(context.Background(), "u-peer", *video, SendOptions{})
		var mutation *MutationError
		if !errors.As(err, &mutation) || mutation.Mutation.Outcome != fault.NotAttempted || f.sends != 0 || api.order[len(api.order)-1] != stage {
			t.Fatal("a failed upload must stop before the message", err)
		}
	}
}

func TestMediaWithoutLetterSealing(t *testing.T) {
	photo, video := mediaFixtures(t)
	c, f, crypto, _ := setup(t, false)
	api := &mediaAPI{fakeAPI: f, flow: 1, objects: map[string][]byte{}}
	c.crypto = &fileCrypto{fakeCrypto: crypto}
	c.Session.NewClient = func(string) session.API { return api }
	f.group = &line.E2EEGroupSharedKey{GroupKeyID: 33, Creator: "u-self", CreatorKeyID: 11, ReceiverKeyID: 11, EncryptedSharedKey: "wrapped"}
	_, err := c.SendMediaContext(context.Background(), "u-peer", *video, SendOptions{AllowPlaintext: true})
	var safe *fault.Error
	if !errors.As(err, &safe) || safe.Code != "plain_video_unavailable" || f.sends != 0 || len(api.order) != 0 {
		t.Fatal("plain video must be refused before anything is sent", err)
	}
	if _, err := c.SendMediaContext(context.Background(), "u-peer", *photo, SendOptions{AllowPlaintext: true}); err != nil || !bytes.Equal(api.objects["plain/image"], photo.file.Data) {
		t.Fatal("plain photo was not sent", err)
	}
}

func TestMediaPreparation(t *testing.T) {
	still := mediaJPEG(t, 40, 20)
	for name, bad := range map[string]Attachment{"not a video": still, "empty": {Name: "a.mp4"}} {
		if _, err := PrepareVideo(context.Background(), bad, still, 1000); err == nil {
			t.Fatal("accepted", name)
		}
	}
	large, err := PreparePhoto(context.Background(), mediaJPEG(t, 4000, 3000))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(large.file.Data))
	if err != nil || cfg.Width*cfg.Height > photoPixels || cfg.Width < 2900 {
		t.Fatal("photo was not kept readable", cfg.Width, cfg.Height, err)
	}
}
