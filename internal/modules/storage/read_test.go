package storage

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/tools"
	"golang.org/x/text/encoding/charmap"
)

func readFile(t *testing.T, store *LocalStore, path string) tools.Result {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"path": path})
	result, err := NewReadTool(store).Execute(context.Background(), tools.Call{Args: args})
	if err != nil {
		t.Fatalf("storage_read: %v", err)
	}
	return result
}

func zipped(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// onePagePDF is a minimal PDF whose page shows text.
func onePagePDF(text string) []byte {
	stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return buf.Bytes()
}

func TestStorageReadReadsAttachmentsAndDocumentsAsText(t *testing.T) {
	store, err := NewLocalStore(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	cp1251, _ := charmap.Windows1251.NewEncoder().String("Привет из Windows")
	docx := zipped(t, map[string]string{
		"[Content_Types].xml": "<Types/>",
		"word/document.xml":   `<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>Договор</w:t></w:r><w:r><w:tab/><w:t>№ 7</w:t></w:r></w:p><w:p><w:r><w:t>Второй абзац</w:t></w:r></w:p></w:body></w:document>`,
	})
	xlsx := zipped(t, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Цены" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>Товар</t></si><si><t>Цена</t></si><si><r><t>Мо</t></r><r><t>локо</t></r></si></sst>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row><row><c r="A2" t="s"><v>2</v></c><c r="C2"><v>89.5</v></c></row></sheetData></worksheet>`,
	})
	archive := zipped(t, map[string]string{"src/main.go": "package main"})
	for name, content := range map[string][]byte{
		"telegram/files/note.txt": []byte(cp1251),
		"telegram/files/doc.docx": docx,
		"telegram/files/t.xlsx":   xlsx,
		"telegram/files/a.zip":    archive,
		"telegram/files/r.pdf":    onePagePDF("Hello PDF"),
		"telegram/files/v.mp4":    {0, 0, 0, 0x18, 'f', 't', 'y', 'p'},
	} {
		if _, err := store.SaveTemporary(name, content, name, nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{
		"telegram/files/note.txt":           "Привет из Windows",
		"temporary/telegram/files/doc.docx": "Договор\t№ 7\nВторой абзац",
		"telegram/files/t.xlsx":             "--- sheet Цены ---\nТовар\tЦена\nМолоко\t\t89.5",
		"telegram/files/a.zip":              "src/main.go (12 bytes)",
		"telegram/files/r.pdf":              "Hello PDF",
	} {
		result := readFile(t, store, path)
		if result.Status != tools.ResultStatusSuccess || !strings.Contains(result.Content, want) {
			t.Errorf("storage_read %s = %s %q, want text %q", path, result.Status, result.Content, want)
		}
	}
	video := readFile(t, store, "telegram/files/v.mp4")
	if video.Status != tools.ResultStatusNeutral || !strings.Contains(video.Content, store.LocalPath("telegram/files/v.mp4", true)) {
		t.Errorf("storage_read of a video = %s %q, want its local path", video.Status, video.Content)
	}
}

func TestStoragePathsMatchWhateverUnicodeFormTheNameCameIn(t *testing.T) {
	store, err := NewLocalStore(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	decomposed := "telegram/files/Дизайн.txt"
	saved, err := store.SaveTemporary(decomposed, []byte("macOS"), "Дизайн.txt", nil, "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Path != "telegram/files/Дизайн.txt" {
		t.Fatalf("saved path = %q, want the composed form", saved.Path)
	}
	if result := readFile(t, store, "telegram/files/Дизайн.txt"); result.Status != tools.ResultStatusSuccess {
		t.Fatalf("storage_read by the composed name = %q", result.Content)
	}
	if _, err := store.CopyTemporary(decomposed, "docs/Дизайн.txt"); err != nil {
		t.Fatalf("CopyTemporary by the decomposed name: %v", err)
	}
}
