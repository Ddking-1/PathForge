package games

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const maxDownload = 2 << 30 // 2 GiB

// Asset a GitHub kiadás egy letölthető fájlja.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type release struct {
	Tag    string  `json:"tag_name"`
	Assets []Asset `json:"assets"`
}

var httpClient = &http.Client{Timeout: 0}

// ResolveAsset kiválasztja a profilhoz illő Windowsos archívumot.
func ResolveAsset(ctx context.Context, p Profile) (Asset, error) {
	if p.Repo != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+p.Repo+"/releases/latest", nil)
		if err == nil {
			req.Header.Set("User-Agent", "PathForge/1.0")
			req.Header.Set("Accept", "application/vnd.github+json")
			resp, err := httpClient.Do(req)
			if err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var rel release
					if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel) == nil {
						var re *regexp.Regexp
						if p.AssetMatch != "" {
							re, _ = regexp.Compile(p.AssetMatch)
						}
						for _, a := range rel.Assets {
							if !strings.HasSuffix(strings.ToLower(a.Name), ".zip") {
								continue
							}
							if re == nil || re.MatchString(a.Name) {
								return Asset{Name: a.Name, URL: a.URL, Size: a.Size}, nil
							}
						}
					}
				}
			}
		}
	}
	if p.DirectURL != "" {
		return Asset{Name: filepath.Base(p.DirectURL), URL: p.DirectURL, Size: 0}, nil
	}
	return Asset{}, fmt.Errorf("nincs automatikus letöltési forrás ehhez: %s – töltsd le kézzel: %s", p.Name, p.Download)
}

// Install letölti és kicsomagolja a játékot a games/<Folder> mappába.
func Install(ctx context.Context, p Profile, gamesDir string, progress func(done, total int64)) (string, error) {
	asset, err := ResolveAsset(ctx, p)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(gamesDir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", "pathforge-*.zip.part")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		tmp.Close()
		return "", err
	}
	req.Header.Set("User-Agent", "PathForge/1.0")
	resp, err := httpClient.Do(req)
	if err != nil {
		tmp.Close()
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		tmp.Close()
		return "", fmt.Errorf("letöltési hiba: HTTP %d (%s)", resp.StatusCode, asset.URL)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = asset.Size
	}
	if total > maxDownload {
		tmp.Close()
		return "", errors.New("a letöltés meghaladja a 2 GB-os korlátot")
	}
	n, err := copyProgress(tmp, io.LimitReader(resp.Body, maxDownload+1), total, progress)
	tmp.Close()
	if err != nil {
		return "", err
	}
	if n > maxDownload {
		return "", errors.New("a letöltött fájl túl nagy")
	}
	dest := filepath.Join(gamesDir, p.Folder)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	if err := ExtractZip(tmpName, dest); err != nil {
		return "", err
	}
	if err := writeFile(filepath.Join(dest, "README_IDE_MASOLD.txt"), readmeFor(p)); err != nil {
		return "", err
	}
	return dest, nil
}

func copyProgress(dst io.Writer, src io.Reader, total int64, progress func(done, total int64)) (int64, error) {
	buf := make([]byte, 64*1024)
	var done int64
	last := time.Time{}
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return done, werr
			}
			done += int64(n)
			if progress != nil && (time.Since(last) > 200*time.Millisecond) {
				last = time.Now()
				progress(done, total)
			}
		}
		if err == io.EOF {
			if progress != nil {
				progress(done, total)
			}
			return done, nil
		}
		if err != nil {
			return done, err
		}
	}
}

// ExtractZip biztonságosan kicsomagolja az archívumot, egyetlen gyökérkönyvtárat kihagyva.
func ExtractZip(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("érvénytelen zip: %w", err)
	}
	defer zr.Close()
	root := commonRoot(zr.File)
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if root != "" {
			name = strings.TrimPrefix(name, root)
		}
		name = strings.TrimPrefix(name, "/")
		if name == "" || strings.HasSuffix(name, "/") && f.UncompressedSize64 == 0 {
			continue
		}
		clean := filepath.Clean(filepath.FromSlash(name))
		if clean == "." {
			continue
		}
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			return fmt.Errorf("zip útvonal-kilépés: %s", f.Name)
		}
		target := filepath.Join(destAbs, clean)
		if rel, err := filepath.Rel(destAbs, target); err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("zip útvonal-kilépés: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if f.UncompressedSize64 > 1<<30 {
			return fmt.Errorf("túl nagy fájl az archívumban: %s", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 1<<30))
		out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func commonRoot(files []*zip.File) string {
	root := ""
	for _, f := range files {
		name := strings.TrimPrefix(filepath.ToSlash(f.Name), "/")
		if name == "" || name == "." {
			continue
		}
		parts := strings.SplitN(name, "/", 2)
		if len(parts) < 2 {
			return ""
		}
		if parts[0] == ".." || strings.Contains(parts[0], ":") {
			return ""
		}
		if root == "" {
			root = parts[0] + "/"
		} else if !strings.HasPrefix(name, root) {
			return ""
		}
	}
	if root == "" {
		return ""
	}
	return root
}

// readmeFor a játék mellé generált magyar nyelvű útmutató.
func readmeFor(p Profile) string {
	return fmt.Sprintf(`PathForge – %s
===============================

1. A játék hordozható Windows változatát ide kell kicsomagolni:
   games\%s\

2. A futtatható fájl neve (a launcher automatikusan megkeresi):
   %s

3. Letöltési oldal:
   %s

4. A PathForge a játékot a saját mentésmappájából indítja:
   %%USERPROFILE%%\Saved Games\PathForge_Saves\%s
   (tutorialok és profilkészítés előre beállítva)

5. %s

A mappa tisztán tartható: a személyes mentések NEM ide, hanem a
Saved Games\PathForge_Saves mappába kerülnek.
`, p.Name, p.Folder, strings.Join(p.Exe, " / "), p.Download, p.ExtractAs, p.Note)
}
