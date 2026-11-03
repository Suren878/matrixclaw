package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"golang.org/x/image/bmp"

	"github.com/Suren878/matrixclaw/internal/core"
	localstorage "github.com/Suren878/matrixclaw/internal/modules/storage"
)

// attachmentDaemon is a daemon that keeps what the worker saves and sends.
type attachmentDaemon struct {
	server *httptest.Server
	mu     sync.Mutex
	saved  []localstorage.FileSaveRequest
	sent   []core.HandleMessageInput
}

func newAttachmentDaemon(t *testing.T) *attachmentDaemon {
	t.Helper()
	d := &attachmentDaemon{}
	d.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		d.mu.Lock()
		defer d.mu.Unlock()
		switch r.URL.Path {
		case "/v1/modules/storage/temp":
			var saved localstorage.FileSaveRequest
			_ = json.NewDecoder(r.Body).Decode(&saved)
			d.saved = append(d.saved, saved)
			content, _ := saved.ContentBytes()
			_ = json.NewEncoder(w).Encode(localstorage.TempFileResponse{File: localstorage.TempEntry{Path: saved.Path, Title: saved.Title, MIMEType: saved.MIMEType, Size: int64(len(content))}})
		case "/v1/messages":
			var sent core.HandleMessageInput
			_ = json.NewDecoder(r.Body).Decode(&sent)
			d.sent = append(d.sent, sent)
			_ = json.NewEncoder(w).Encode(core.AcceptRunResult{SessionID: "session-1", Status: core.AcceptRunStatusQueued})
		case "/v1/client-deliveries":
			_ = json.NewEncoder(w).Encode(core.ClientDeliveriesResponse{})
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	t.Cleanup(d.server.Close)
	return d
}

// partKinds are the kinds of a message's parts with their storage paths.
func partKinds(input core.HandleMessageInput) []string {
	var kinds []string
	for _, part := range input.Parts {
		switch {
		case part.Image != nil:
			kinds = append(kinds, "image:"+part.Image.StoragePath+":"+part.Image.MIMEType)
		case part.File != nil:
			kinds = append(kinds, "file:"+part.File.StoragePath+":"+part.File.MIMEType)
		case part.Text != nil:
			kinds = append(kinds, "text:"+part.Text.Text)
		}
	}
	return kinds
}

// filesBotAPI serves every file id from files, by the path its name gives.
type filesBotAPI struct {
	recordingBotAPI
	files    map[string][]byte
	updates  [][]Update
	messages []SendMessageRequest
}

func (a *filesBotAPI) GetFile(_ context.Context, fileID string) (File, error) {
	return File{FileID: fileID, FilePath: "documents/" + fileID, FileSize: int64(len(a.files[fileID]))}, nil
}

func (a *filesBotAPI) DownloadFile(_ context.Context, path string) ([]byte, error) {
	return a.files[strings.TrimPrefix(path, "documents/")], nil
}

func (a *filesBotAPI) GetUpdates(context.Context, GetUpdatesRequest) ([]Update, error) {
	if len(a.updates) == 0 {
		return nil, nil
	}
	next := a.updates[0]
	a.updates = a.updates[1:]
	return next, nil
}

func (a *filesBotAPI) SendMessage(_ context.Context, request SendMessageRequest) (SentMessage, error) {
	a.messages = append(a.messages, request)
	return SentMessage{}, nil
}

func pngImage(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDocumentGoesToTheAgentWithItsCaption(t *testing.T) {
	daemon := newAttachmentDaemon(t)
	api := &filesBotAPI{files: map[string][]byte{"pdf": []byte("%PDF-1.4")}}
	worker := newWorker(Config{BaseURL: daemon.server.URL}, api)

	err := worker.handleTextMessage(context.Background(), &Message{
		MessageID: 1, Chat: Chat{ID: 42, Type: "private"}, From: &User{ID: 42},
		Caption:  "что в договоре?",
		Document: &Document{FileID: "pdf", FileName: "Договор.pdf", MIMEType: "application/pdf", FileSize: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(daemon.sent) != 1 || daemon.sent[0].Text != "что в договоре?" {
		t.Fatalf("sent = %+v, want one message with the caption", daemon.sent)
	}
	kinds := partKinds(daemon.sent[0])
	if len(kinds) != 2 || !strings.HasPrefix(kinds[1], "file:telegram/files/chat42-") || !strings.HasSuffix(kinds[1], "-Договор.pdf:application/pdf") {
		t.Fatalf("parts = %q, want the caption and the PDF as a file", kinds)
	}
	if len(api.messages) != 0 {
		t.Fatalf("bot replies = %+v, want none: the agent answers", api.messages)
	}
}

func TestPictureNoModelTakesGoesToTheAgentAsAFile(t *testing.T) {
	daemon := newAttachmentDaemon(t)
	api := &filesBotAPI{files: map[string][]byte{"svg": []byte("<svg/>")}}
	worker := newWorker(Config{BaseURL: daemon.server.URL}, api)

	err := worker.handleTextMessage(context.Background(), &Message{
		MessageID: 1, Chat: Chat{ID: 42, Type: "private"}, From: &User{ID: 42},
		Document: &Document{FileID: "svg", FileName: "logo.svg", MIMEType: "image/svg+xml", FileSize: 6},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(daemon.sent) != 1 {
		t.Fatalf("sent = %+v, want the SVG sent to the agent", daemon.sent)
	}
	kinds := partKinds(daemon.sent[0])
	if len(kinds) != 2 || !strings.HasSuffix(kinds[1], "-logo.svg:image/svg+xml") || !strings.HasPrefix(kinds[1], "file:telegram/files/") {
		t.Fatalf("parts = %q, want the SVG as a file", kinds)
	}
}

func TestLargePictureIsShownScaledDownAndKeptWhole(t *testing.T) {
	daemon := newAttachmentDaemon(t)
	original := pngImage(t, 5000, 50)
	api := &filesBotAPI{files: map[string][]byte{"wide": original}}
	worker := newWorker(Config{BaseURL: daemon.server.URL}, api)

	err := worker.handleTextMessage(context.Background(), &Message{
		MessageID: 1, Chat: Chat{ID: 42, Type: "private"}, From: &User{ID: 42},
		Document: &Document{FileID: "wide", FileName: "panorama.png", MIMEType: "image/png", FileSize: int64(len(original))},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(daemon.sent) != 1 {
		t.Fatalf("sent = %+v", daemon.sent)
	}
	kinds := partKinds(daemon.sent[0])
	if len(kinds) != 3 || kinds[0] != "text:Describe this image." || !strings.HasPrefix(kinds[1], "image:telegram/images/") || !strings.HasPrefix(kinds[2], "file:telegram/files/") {
		t.Fatalf("parts = %q, want the scaled picture and the original file", kinds)
	}
	var shown []byte
	for _, saved := range daemon.saved {
		if strings.HasPrefix(saved.Path, "telegram/images/") {
			shown, _ = saved.ContentBytes()
		}
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(shown))
	if err != nil || config.Width != maxFittedImageSide {
		t.Fatalf("shown picture %dx%d (%v), want it %d wide", config.Width, config.Height, err, maxFittedImageSide)
	}
}

func TestFileOverTheBotDownloadLimitIsRefused(t *testing.T) {
	api := &filesBotAPI{}
	worker := newWorker(Config{}, api)
	err := worker.handleTextMessage(context.Background(), &Message{
		MessageID: 1, Chat: Chat{ID: 42, Type: "private"}, From: &User{ID: 42},
		Document: &Document{FileID: "big", FileName: "big.bin", FileSize: maxTelegramDownloadBytes + 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(api.messages) != 1 || !strings.Contains(api.messages[0].Text, "up to 20 MB") {
		t.Fatalf("bot replies = %+v, want the 20 MB limit", api.messages)
	}
}

func TestVideoNoteGoesToTheAgentAsAFile(t *testing.T) {
	daemon := newAttachmentDaemon(t)
	api := &filesBotAPI{files: map[string][]byte{"note": []byte("video")}}
	worker := newWorker(Config{BaseURL: daemon.server.URL}, api)

	err := worker.handleTextMessage(context.Background(), &Message{
		MessageID: 7, Chat: Chat{ID: 42, Type: "private"}, From: &User{ID: 42},
		Caption:   "what is said here?",
		VideoNote: &Video{FileID: "note", FileSize: 5, Duration: 12},
	})
	if err != nil {
		t.Fatal(err)
	}
	kinds := partKinds(daemon.sent[0])
	if daemon.sent[0].Text != "what is said here?" || len(kinds) != 2 || !strings.HasPrefix(kinds[1], "file:telegram/videos/chat42-") || !strings.HasSuffix(kinds[1], ":video/mp4") {
		t.Fatalf("sent %q with parts %q", daemon.sent[0].Text, kinds)
	}
}

func TestAlbumGoesToTheAgentAsOneMessage(t *testing.T) {
	daemon := newAttachmentDaemon(t)
	photo := pngImage(t, 20, 20)
	album := func(id int64, fileID string, caption string) Update {
		return Update{UpdateID: id, Message: &Message{
			MessageID: id, Chat: Chat{ID: 42, Type: "private"}, From: &User{ID: 42}, MediaGroupID: "album", Caption: caption,
			Photo: []PhotoSize{{FileID: fileID, Width: 20, Height: 20}},
		}}
	}
	api := &filesBotAPI{
		files: map[string][]byte{"one": photo, "two": photo, "doc": []byte("text")},
		// The album ends one batch and goes on in the next.
		updates: [][]Update{{album(1, "one", "сравни"), album(2, "two", "")}, {album(3, "doc", "")}},
	}
	api.updates[1][0].Message.Photo = nil
	api.updates[1][0].Message.Document = &Document{FileID: "doc", FileName: "notes.txt", MIMEType: "text/plain"}
	worker := newWorker(Config{BaseURL: daemon.server.URL}, api)

	if err := worker.pollOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(daemon.sent) != 1 {
		t.Fatalf("messages sent = %d, want the album as one", len(daemon.sent))
	}
	kinds := partKinds(daemon.sent[0])
	if daemon.sent[0].Text != "сравни" || len(kinds) != 4 || !strings.HasPrefix(kinds[1], "image:") || !strings.HasPrefix(kinds[2], "image:") || !strings.HasPrefix(kinds[3], "file:") {
		t.Fatalf("sent %q with parts %q, want the caption, both photos and the file", daemon.sent[0].Text, kinds)
	}
	if got := worker.offset.Load(); got != 4 {
		t.Fatalf("offset = %d, want 4", got)
	}
}

func TestReplyToAPhotoSendsThePhotoAgain(t *testing.T) {
	daemon := newAttachmentDaemon(t)
	api := &filesBotAPI{files: map[string][]byte{"photo": pngImage(t, 20, 20)}}
	worker := newWorker(Config{BaseURL: daemon.server.URL}, api)

	err := worker.handleTextMessage(context.Background(), &Message{
		MessageID: 9, Chat: Chat{ID: 42, Type: "private"}, From: &User{ID: 42},
		Text:           "сделай его синим",
		ReplyToMessage: &Message{MessageID: 8, Chat: Chat{ID: 42}, Photo: []PhotoSize{{FileID: "photo", Width: 20, Height: 20}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	kinds := partKinds(daemon.sent[0])
	if daemon.sent[0].Text != "сделай его синим" || len(kinds) != 2 || !strings.HasPrefix(kinds[1], "image:telegram/images/") {
		t.Fatalf("sent %q with parts %q, want the text and the replied photo", daemon.sent[0].Text, kinds)
	}
}

func TestStillStickerIsShownAndAnimatedOneNamed(t *testing.T) {
	daemon := newAttachmentDaemon(t)
	api := &filesBotAPI{files: map[string][]byte{"still": pngImage(t, 20, 20)}}
	worker := newWorker(Config{BaseURL: daemon.server.URL}, api)
	for i, sticker := range []Sticker{{FileID: "still", Emoji: "😀"}, {FileID: "moving", Emoji: "🔥", IsAnimated: true}} {
		if err := worker.handleTextMessage(context.Background(), &Message{MessageID: int64(i + 1), Chat: Chat{ID: 42, Type: "private"}, From: &User{ID: 42}, Sticker: &sticker}); err != nil {
			t.Fatal(err)
		}
	}
	if len(daemon.sent) != 2 {
		t.Fatalf("sent = %+v", daemon.sent)
	}
	if kinds := partKinds(daemon.sent[0]); daemon.sent[0].Text != "Sticker 😀" || len(kinds) != 2 || !strings.HasPrefix(kinds[1], "image:telegram/stickers/") {
		t.Fatalf("still sticker sent %q with %q", daemon.sent[0].Text, kinds)
	}
	if daemon.sent[1].Text != "Sticker 🔥" || len(daemon.sent[1].Parts) > 1 {
		t.Fatalf("animated sticker sent %q with %+v", daemon.sent[1].Text, daemon.sent[1].Parts)
	}
}

func TestBMPIsShownAsPNG(t *testing.T) {
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	fitted, err := fitImage(buf.Bytes())
	if err != nil || !fitted.changed || fitted.mimeType != fittedImageMIMEJPEG && fitted.mimeType != fittedImageMIMEPNG {
		t.Fatalf("fitted = %v %v, want a converted picture", fitted.mimeType, err)
	}
}

func TestSteeringARunningTaskIsAcknowledgedAndItsRunDelivered(t *testing.T) {
	var deliveryQueries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/messages":
			_ = json.NewEncoder(w).Encode(core.AcceptRunResult{SessionID: "session-1", Status: core.AcceptRunStatusSteered, Input: &core.SessionInput{ID: "input-1", TargetRunID: "run-1"}})
		case "/v1/client-deliveries":
			deliveryQueries = append(deliveryQueries, r.URL.Query().Get("run_id"))
			_ = json.NewEncoder(w).Encode(core.ClientDeliveriesResponse{})
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()
	api := &approvalBotAPI{}
	worker := newWorker(Config{BaseURL: server.URL}, api)

	if err := worker.sendUserMessage(context.Background(), chatTarget{kind: telegramTargetChat, chatID: 42, externalKey: "42"}, "also check the logs"); err != nil {
		t.Fatal(err)
	}

	if len(api.sent) != 1 || api.sent[0].Text != "Sent to the running task." {
		t.Fatalf("sent = %+v", api.sent)
	}
	if len(deliveryQueries) != 1 || deliveryQueries[0] != "run-1" {
		t.Fatalf("delivery queries = %q", deliveryQueries)
	}
}
