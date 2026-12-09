package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"pathforge/internal/netx"
	"pathforge/internal/proto"
)

const (
	// MaxFileSize a fájlátvitel felső korlátja (4 GiB).
	MaxFileSize = int64(4) << 30
	// MaxFileName a fájlnév hossza.
	MaxFileName = 180
)

// sendFileHeader a fájlátviteli csatorna fejléce.
type sendFileHeader struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	From string `json:"from"`
}

// sanitizeFileName biztonságos, csak a fájlnevet megtartó alakot ad.
func sanitizeFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	var b strings.Builder
	for _, r := range name {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || unicode.IsControl(r) {
			b.WriteRune('_')
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(strings.Trim(b.String(), "."))
	if out == "" || out == "." || out == ".." {
		out = "pathforge-fajl"
	}
	if len(out) > MaxFileName {
		ext := filepath.Ext(out)
		if len(ext) > 16 {
			ext = ""
		}
		out = out[:MaxFileName-len(ext)] + ext
	}
	return out
}

func uniquePath(dir, name string) string {
	target := filepath.Join(dir, name)
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		return target
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, time.Now().UnixNano(), ext))
}

func (a *App) addFileRecord(rec FileRecord) FileRecord {
	if rec.TS == 0 {
		rec.TS = time.Now().Unix()
	}
	a.mu.Lock()
	a.files = append(a.files, rec)
	if len(a.files) > 100 {
		a.files = a.files[len(a.files)-100:]
	}
	a.mu.Unlock()
	a.Publish("files", "update", rec)
	return rec
}

// Files visszaadja a legutóbbi átvitelek listáját.
func (a *App) Files() []FileRecord {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]FileRecord(nil), a.files...)
}

// handleFileStream fogadja a peer által küldött fájlt a Downloads\PathForge mappába.
func (a *App) handleFileStream(s *Session, st netx.Stream) {
	line, err := readLineDirect(st, 8192)
	if err != nil {
		return
	}
	var hdr sendFileHeader
	if json.Unmarshal(line, &hdr) != nil {
		return
	}
	if hdr.Size < 0 || hdr.Size > MaxFileSize {
		_ = writeJSONLine(st, map[string]string{"error": "a fájl túl nagy (max 4 GB)"})
		return
	}
	name := sanitizeFileName(hdr.Name)
	if err := os.MkdirAll(a.Paths.Downloads, 0o755); err != nil {
		return
	}
	target := uniquePath(a.Paths.Downloads, name)
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	rec := a.addFileRecord(FileRecord{
		ID: hdr.ID, Name: filepath.Base(target), Size: hdr.Size, Path: target,
		From: cleanRemoteName(hdr.From), FromID: s.ID, Direction: "in", Status: "receiving",
	})
	if hdr.ID == "" {
		rec.ID = a.nextID()
	}
	_ = writeJSONLine(st, map[string]string{"ok": rec.ID})
	var written int64
	if hdr.Size > 0 {
		written, err = io.CopyN(out, st, hdr.Size)
	} else {
		written, err = io.Copy(out, io.LimitReader(st, MaxFileSize+1))
	}
	closeErr := out.Close()
	if err != nil || closeErr != nil || written > MaxFileSize {
		_ = os.Remove(target)
		rec.Status = "error"
		rec.Error = "átviteli hiba"
		a.addFileRecord(rec)
		a.Publish("toast", "file", "A fájlátvétel megszakadt: "+rec.Name)
		return
	}
	rec.Size = written
	rec.Status = "done"
	rec.Progress = 100
	a.addFileRecord(rec)
	a.logf("fájl érkezett: %s (%d byte) tőle: %s", rec.Name, written, rec.From)
	a.Publish("toast", "file", "Fájl érkezett: "+rec.Name)
}

// SendFileToPeer elküldi a fájlt egy kapcsolódó peernek.
func (a *App) SendFileToPeer(peerID, name string, size int64, r io.Reader) (FileRecord, error) {
	if size <= 0 || size > MaxFileSize {
		return FileRecord{}, errors.New("a fájlméret érvénytelen vagy meghaladja a 4 GB-ot")
	}
	a.mu.RLock()
	sess := a.sessions[peerID]
	a.mu.RUnlock()
	if sess == nil {
		return FileRecord{}, errors.New("nincs élő kapcsolat ezzel a peerrel")
	}
	st, err := sess.conn.Mux.OpenStream()
	if err != nil {
		return FileRecord{}, err
	}
	defer st.Close()
	if _, err := st.Write([]byte{'F'}); err != nil {
		return FileRecord{}, err
	}
	name = sanitizeFileName(name)
	id := a.nextID()
	hdr := sendFileHeader{ID: id, Name: name, Size: size, From: a.effectiveName()}
	if err := writeJSONLine(st, hdr); err != nil {
		return FileRecord{}, err
	}
	rec := a.addFileRecord(FileRecord{
		ID: id, Name: name, Size: size, From: a.effectiveName(), FromID: a.Ident.ID,
		Direction: "out", Status: "sending",
	})
	_ = st.SetWriteDeadline(time.Now().Add(2 * time.Minute))
	written, err := io.CopyN(st, r, size)
	_ = st.SetWriteDeadline(time.Time{})
	if err != nil {
		rec.Status = "error"
		rec.Error = err.Error()
		a.addFileRecord(rec)
		return rec, err
	}
	rec.Size = written
	rec.Status = "done"
	rec.Progress = 100
	a.addFileRecord(rec)
	a.logf("fájl elküldve: %s -> %s (%d byte)", name, a.PeerName(peerID), written)
	return rec, nil
}

// SaveLocalUpload a böngészőből feltöltött fájlt helyben, a Downloads\PathForge mappába menti.
func (a *App) SaveLocalUpload(name string, size int64, r io.Reader) (FileRecord, error) {
	if size > MaxFileSize {
		return FileRecord{}, errors.New("a fájl meghaladja a 4 GB-os korlátot")
	}
	name = sanitizeFileName(name)
	if err := os.MkdirAll(a.Paths.Downloads, 0o755); err != nil {
		return FileRecord{}, err
	}
	target := uniquePath(a.Paths.Downloads, name)
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return FileRecord{}, err
	}
	written, err := io.Copy(out, io.LimitReader(r, MaxFileSize+1))
	closeErr := out.Close()
	if err != nil || closeErr != nil || written > MaxFileSize {
		_ = os.Remove(target)
		return FileRecord{}, errors.New("a fájl mentése sikertelen")
	}
	rec := a.addFileRecord(FileRecord{
		ID: a.nextID(), Name: filepath.Base(target), Size: written, Path: target,
		From: a.effectiveName(), FromID: a.Ident.ID, Direction: "local", Status: "done", Progress: 100,
	})
	a.logf("helyi feltöltés mentve: %s", rec.Path)
	return rec, nil
}

var _ = proto.StreamHeader{}
