package storage

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// errNotText is a file storage_read has no text for: a picture, a video, an
// archive it cannot open or a format it does not know.
var errNotText = errors.New("not a text file")

// maxZipListing caps the entries listed for an archive.
const maxZipListing = 500

// maxDocumentPartBytes caps one XML part read out of an office document.
const maxDocumentPartBytes = 64 << 20

// DocumentText is the text of a stored file, with what it was read as: plain
// text in UTF-8, UTF-16 or Windows-1251, a PDF, an office document or the
// listing of an archive.
func DocumentText(name string, mimeType string, data []byte) (string, string, error) {
	ext := strings.ToLower(path.Ext(name))
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return pdfText(data)
	case isZip(data):
		return zipText(ext, data)
	}
	if text, ok := plainText(data, ext, mimeType); ok {
		return text, "text", nil
	}
	return "", "", errNotText
}

func isZip(data []byte) bool {
	return bytes.HasPrefix(data, []byte("PK\x03\x04")) || bytes.HasPrefix(data, []byte("PK\x05\x06"))
}

// plainText decodes text without NUL bytes: UTF-8, UTF-16 with a byte order
// mark, else Windows-1251, which Russian Windows saves text files in.
func plainText(data []byte, ext string, mimeType string) (string, bool) {
	switch {
	case bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}):
		data = data[3:]
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}), bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		decoded, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data)
		return string(decoded), err == nil
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", false
	}
	if utf8.Valid(data) {
		return string(data), true
	}
	if !textLike(ext, mimeType) {
		return "", false
	}
	decoded, err := charmap.Windows1251.NewDecoder().Bytes(data)
	return string(decoded), err == nil
}

func textLike(ext string, mimeType string) bool {
	if strings.HasPrefix(mimeType, "text/") {
		return true
	}
	switch ext {
	case ".txt", ".csv", ".tsv", ".md", ".log", ".ini", ".cfg", ".conf", ".srt", ".vtt", ".xml", ".html", ".htm", ".json", ".sql", ".rtf":
		return true
	}
	return false
}

func pdfText(data []byte) (text string, format string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			text, format, err = "", "", fmt.Errorf("read PDF: %v", recovered)
		}
	}()
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", "", fmt.Errorf("read PDF: %w", err)
	}
	var out strings.Builder
	pages := reader.NumPage()
	for i := 1; i <= pages; i++ {
		if page := strings.TrimSpace(pageText(reader.Page(i))); page != "" {
			fmt.Fprintf(&out, "--- page %d ---\n%s\n\n", i, page)
		}
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", "", fmt.Errorf("the PDF has %d pages but no text layer; it may be a scan, which needs OCR", pages)
	}
	return strings.TrimSpace(out.String()), fmt.Sprintf("PDF, %d pages", pages), nil
}

// pageText is the text of a PDF page in drawing order, with spaces and line
// breaks where the glyphs leave gaps; PDFs from TeX draw no space characters.
func pageText(page pdf.Page) string {
	var out strings.Builder
	var prev pdf.Text
	for i, glyph := range page.Content().Text {
		if strings.TrimSpace(glyph.S) == "" && glyph.S != " " {
			continue
		}
		if i > 0 {
			size := max(prev.FontSize, glyph.FontSize, 1)
			switch {
			case math.Abs(glyph.Y-prev.Y) > size/2 || glyph.X < prev.X-size:
				out.WriteString("\n")
			case glyph.X-(prev.X+prev.W) > size/5 && !strings.HasSuffix(prev.S, " ") && !strings.HasPrefix(glyph.S, " "):
				out.WriteString(" ")
			}
		}
		out.WriteString(glyph.S)
		prev = glyph
	}
	return collapseBlankLines(out.String())
}

func zipText(ext string, data []byte) (string, string, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", "", fmt.Errorf("read archive: %w", err)
	}
	files := map[string]*zip.File{}
	for _, file := range archive.File {
		files[file.Name] = file
	}
	switch {
	case files["word/document.xml"] != nil:
		text, err := xmlText(files["word/document.xml"], wordLayout)
		return text, "Word document", err
	case files["ppt/presentation.xml"] != nil:
		return slidesText(archive.File)
	case files["xl/workbook.xml"] != nil:
		return workbookText(files)
	case files["content.xml"] != nil && files["mimetype"] != nil:
		text, err := xmlText(files["content.xml"], openDocumentLayout)
		return text, "OpenDocument", err
	}
	if ext == ".docx" || ext == ".xlsx" || ext == ".pptx" {
		return "", "", fmt.Errorf("the %s file has no document inside; it may be damaged", ext)
	}
	return zipListing(archive.File), "zip archive listing", nil
}

func zipListing(files []*zip.File) string {
	var out strings.Builder
	fmt.Fprintf(&out, "%d entries:\n", len(files))
	for i, file := range files {
		if i == maxZipListing {
			fmt.Fprintf(&out, "... and %d more\n", len(files)-maxZipListing)
			break
		}
		fmt.Fprintf(&out, "%s (%d bytes)\n", file.Name, file.UncompressedSize64)
	}
	return strings.TrimSpace(out.String())
}

// xmlLayout says which elements hold text and what an element's start or
// end adds to it.
type xmlLayout struct {
	text   map[string]bool
	breaks func(name string, end bool) string
}

var (
	wordLayout         = xmlLayout{text: map[string]bool{"t": true}, breaks: wordBreaks}
	slideLayout        = xmlLayout{text: map[string]bool{"t": true}, breaks: slideBreaks}
	openDocumentLayout = xmlLayout{text: map[string]bool{"p": true, "h": true, "span": true}, breaks: openDocumentBreaks}
)

func wordBreaks(name string, end bool) string {
	switch {
	case name == "tab" && !end:
		return "\t"
	case (name == "br" || name == "cr") && !end:
		return "\n"
	case name == "p" && end, name == "tr" && end:
		return "\n"
	case name == "tc" && end:
		return "\t"
	}
	return ""
}

func slideBreaks(name string, end bool) string {
	switch {
	case name == "br" && !end:
		return "\n"
	case name == "p" && end:
		return "\n"
	}
	return ""
}

func openDocumentBreaks(name string, end bool) string {
	switch {
	case name == "tab" && !end:
		return "\t"
	case name == "s" && !end:
		return " "
	case name == "line-break" && !end:
		return "\n"
	case (name == "p" || name == "h" || name == "table-row") && end:
		return "\n"
	case name == "table-cell" && end:
		return "\t"
	}
	return ""
}

// xmlText is the character data of an XML part inside the layout's text
// elements, with its breaks.
func xmlText(file *zip.File, layout xmlLayout) (string, error) {
	reader, err := file.Open()
	if err != nil {
		return "", err
	}
	defer func() { _ = reader.Close() }()
	decoder := xml.NewDecoder(io.LimitReader(reader, maxDocumentPartBytes))
	var out strings.Builder
	inText := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("read %s: %w", file.Name, err)
		}
		switch t := token.(type) {
		case xml.StartElement:
			if layout.text[t.Name.Local] {
				inText++
			}
			out.WriteString(layout.breaks(t.Name.Local, false))
		case xml.EndElement:
			if layout.text[t.Name.Local] {
				inText--
			}
			out.WriteString(layout.breaks(t.Name.Local, true))
		case xml.CharData:
			if inText > 0 {
				out.Write(t)
			}
		}
	}
	return strings.TrimSpace(collapseBlankLines(out.String())), nil
}

func collapseBlankLines(text string) string {
	lines := strings.Split(text, "\n")
	out := lines[:0]
	blank := 0
	for _, line := range lines {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func slidesText(files []*zip.File) (string, string, error) {
	type slide struct {
		number int
		file   *zip.File
	}
	var slides []slide
	for _, file := range files {
		name := strings.TrimPrefix(file.Name, "ppt/slides/slide")
		if name == file.Name || strings.Contains(name, "/") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		if number, err := strconv.Atoi(strings.TrimSuffix(name, ".xml")); err == nil {
			slides = append(slides, slide{number, file})
		}
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].number < slides[j].number })
	var out strings.Builder
	for _, s := range slides {
		text, err := xmlText(s.file, slideLayout)
		if err != nil {
			return "", "", err
		}
		fmt.Fprintf(&out, "--- slide %d ---\n%s\n\n", s.number, text)
	}
	return strings.TrimSpace(out.String()), fmt.Sprintf("PowerPoint, %d slides", len(slides)), nil
}

// workbookText is every sheet of an Excel workbook, one row a line with the
// cells tab-separated, the values as Excel stores them.
func workbookText(files map[string]*zip.File) (string, string, error) {
	var shared []string
	if file := files["xl/sharedStrings.xml"]; file != nil {
		var table struct {
			Items []struct {
				Text string   `xml:"t"`
				Runs []string `xml:"r>t"`
			} `xml:"si"`
		}
		if err := decodeXMLPart(file, &table); err != nil {
			return "", "", err
		}
		for _, item := range table.Items {
			shared = append(shared, item.Text+strings.Join(item.Runs, ""))
		}
	}
	sheets, err := workbookSheets(files)
	if err != nil {
		return "", "", err
	}
	var out strings.Builder
	for _, sheet := range sheets {
		file := files[sheet.path]
		if file == nil {
			continue
		}
		var data struct {
			Rows []struct {
				Cells []struct {
					Ref    string `xml:"r,attr"`
					Type   string `xml:"t,attr"`
					Value  string `xml:"v"`
					Inline string `xml:"is>t"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		if err := decodeXMLPart(file, &data); err != nil {
			return "", "", err
		}
		fmt.Fprintf(&out, "--- sheet %s ---\n", sheet.name)
		for _, row := range data.Rows {
			var cells []string
			for _, cell := range row.Cells {
				value := cell.Value
				switch cell.Type {
				case "s":
					if index, err := strconv.Atoi(value); err == nil && index >= 0 && index < len(shared) {
						value = shared[index]
					}
				case "inlineStr":
					value = cell.Inline
				}
				for column := columnIndex(cell.Ref); len(cells) < column; {
					cells = append(cells, "")
				}
				cells = append(cells, value)
			}
			out.WriteString(strings.TrimRight(strings.Join(cells, "\t"), "\t") + "\n")
		}
		out.WriteString("\n")
	}
	return strings.TrimSpace(out.String()), fmt.Sprintf("Excel workbook, %d sheets", len(sheets)), nil
}

type workbookSheet struct {
	name string
	path string
}

// workbookSheets are the workbook's sheets in its order with their parts.
func workbookSheets(files map[string]*zip.File) ([]workbookSheet, error) {
	var book struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			ID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := decodeXMLPart(files["xl/workbook.xml"], &book); err != nil {
		return nil, err
	}
	targets := map[string]string{}
	if file := files["xl/_rels/workbook.xml.rels"]; file != nil {
		var rels struct {
			Items []struct {
				ID     string `xml:"Id,attr"`
				Target string `xml:"Target,attr"`
			} `xml:"Relationship"`
		}
		if err := decodeXMLPart(file, &rels); err != nil {
			return nil, err
		}
		for _, rel := range rels.Items {
			target := strings.TrimPrefix(rel.Target, "/")
			if !strings.HasPrefix(target, "xl/") {
				target = path.Join("xl", target)
			}
			targets[rel.ID] = target
		}
	}
	sheets := make([]workbookSheet, 0, len(book.Sheets))
	for i, sheet := range book.Sheets {
		target := targets[sheet.ID]
		if target == "" {
			target = fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)
		}
		sheets = append(sheets, workbookSheet{name: sheet.Name, path: target})
	}
	return sheets, nil
}

// columnIndex is the zero-based column of a cell reference such as "C7".
func columnIndex(ref string) int {
	column := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		column = column*26 + int(r-'A'+1)
	}
	return max(column-1, 0)
}

func decodeXMLPart(file *zip.File, out any) error {
	reader, err := file.Open()
	if err != nil {
		return err
	}
	defer func() { _ = reader.Close() }()
	if err := xml.NewDecoder(io.LimitReader(reader, maxDocumentPartBytes)).Decode(out); err != nil {
		return fmt.Errorf("read %s: %w", file.Name, err)
	}
	return nil
}
