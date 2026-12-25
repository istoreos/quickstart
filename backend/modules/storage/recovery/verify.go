package recovery

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"

	"lukechampine.com/blake3"
)

type FileVerification struct {
	Files       int    `json:"files"`
	Directories int    `json:"directories"`
	Symlinks    int    `json:"symlinks"`
	Bytes       int64  `json:"bytes,string"`
	Method      string `json:"method"`
}

// VerifyRestored reads the engine's versioned manifest and independently reads
// destination bytes. A repository check alone is never labelled restore proof.
func VerifyRestored(ctx context.Context, manifest io.Reader, destination *os.Root, repository, revision string) (FileVerification, error) {
	result := FileVerification{Method: "independent-readback-blake3-256"}
	scanner := bufio.NewScanner(io.LimitReader(manifest, 64*1024*1024+1))
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	seen := map[string]bool{}
	header, footer := false, false
	for scanner.Scan() {
		if e := ctx.Err(); e != nil {
			return result, e
		}
		var line struct {
			Type          string `json:"type"`
			SchemaVersion int    `json:"schemaVersion"`
			Algorithm     string `json:"contentHashAlgorithm"`
			Repository    string `json:"repoID"`
			Revision      string `json:"revisionID"`
			Path          string `json:"path"`
			Kind          string `json:"kind"`
			Size          int64  `json:"size"`
			Hash          string `json:"contentHash"`
			Link          string `json:"symlinkTarget"`
			Mode          uint32 `json:"mode"`
			Complete      bool   `json:"complete"`
			Count         int    `json:"entryCount"`
		}
		if json.Unmarshal(scanner.Bytes(), &line) != nil || footer {
			return result, errors.New("BACKUP_MANIFEST_INVALID")
		}
		switch line.Type {
		case "header":
			if header || line.SchemaVersion != 1 || line.Algorithm != "blake3-256" || line.Repository != repository || line.Revision != revision {
				return result, errors.New("BACKUP_MANIFEST_IDENTITY_INVALID")
			}
			header = true
		case "entry":
			if !header || line.Path == "." || path.Clean(line.Path) != line.Path || !fs.ValidPath(line.Path) || seen[line.Path] || len(seen) >= 200000 {
				return result, errors.New("BACKUP_MANIFEST_PATH_INVALID")
			}
			seen[line.Path] = true
			info, e := destination.Lstat(line.Path)
			if e != nil {
				return result, errors.New("RESTORE_VERIFY_ENTRY_MISSING")
			}
			switch line.Kind {
			case "file":
				if !info.Mode().IsRegular() || info.Size() != line.Size || line.Size < 0 || len(line.Hash) != 64 {
					return result, errors.New("RESTORE_VERIFY_FILE_METADATA_DIFFERS")
				}
				file, e := destination.Open(line.Path)
				if e != nil {
					return result, e
				}
				hash := blake3.New(32, nil)
				_, e = copyImageFile(ctx, hash, file, line.Size)
				file.Close()
				if e != nil {
					return result, e
				}
				if hex.EncodeToString(hash.Sum(nil)) != line.Hash {
					return result, errors.New("RESTORE_VERIFY_CONTENT_DIFFERS")
				}
				result.Files++
				result.Bytes += line.Size
			case "directory":
				if !info.IsDir() {
					return result, errors.New("RESTORE_VERIFY_DIRECTORY_DIFFERS")
				}
				result.Directories++
			case "symlink":
				if info.Mode()&os.ModeSymlink == 0 {
					return result, errors.New("RESTORE_VERIFY_LINK_DIFFERS")
				}
				actual, e := destination.Readlink(line.Path)
				if e != nil || actual != line.Link {
					return result, errors.New("RESTORE_VERIFY_LINK_DIFFERS")
				}
				result.Symlinks++
			default:
				return result, errors.New("RESTORE_VERIFY_KIND_UNSUPPORTED")
			}
			if line.Kind != "symlink" && uint32(info.Mode().Perm()) != line.Mode&0777 {
				return result, errors.New("RESTORE_VERIFY_MODE_DIFFERS")
			}
		case "footer":
			if !header || !line.Complete || line.Count != len(seen) {
				return result, errors.New("BACKUP_MANIFEST_INCOMPLETE")
			}
			footer = true
		default:
			return result, errors.New("BACKUP_MANIFEST_SCHEMA_UNSUPPORTED")
		}
	}
	if e := scanner.Err(); e != nil {
		return result, e
	}
	if !header || !footer {
		return result, errors.New("BACKUP_MANIFEST_INCOMPLETE")
	}
	e := fs.WalkDir(destination.FS(), ".", func(name string, entry fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		if name != "." && !seen[name] {
			return errors.New("RESTORE_VERIFY_UNEXPECTED_ENTRY")
		}
		return nil
	})
	return result, e
}
