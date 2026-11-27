// Package backup saves and restores a DCS player's profile: the parts of the
// Saved Games folder that are painful to lose — the logbook, the control
// bindings, the options — as a single portable archive, with the categories to
// include chosen per call.
//
// It is deliberately self-contained and filesystem-only: no database, no DCS
// install beyond the Saved Games path. The archive is a plain zip (manifest.json
// plus a files/ tree), so a user can also open it with any zip tool.
package backup

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Category is one selectable group of the profile. Paths are relative to the
// Saved Games folder and may be files or directories; a path that does not exist
// is simply skipped when backing up (a player may have no Kneeboard, no Mods…).
type Category struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Paths   []string `json:"paths"`
	Default bool     `json:"default"`
	Note    string   `json:"note,omitempty"`
	// Large marks categories that can be many hundreds of MB (Mods, Missions),
	// so the UI can warn before selecting them.
	Large bool `json:"large,omitempty"`
}

// Categories is the fixed catalogue offered to the CLI, the API and the UI.
var Categories = []Category{
	{
		ID: "logbook", Label: "Logbook & modules", Default: true,
		Paths: []string{"MissionEditor/logbook.lua", "MissionEditor/modules.lua"},
	},
	{
		ID: "input", Label: "Control bindings", Default: true,
		Paths: []string{"Config/Input"},
	},
	{
		ID: "config", Label: "Options & manager config", Default: true,
		Paths: []string{"Config/options.lua", "Config/dcsmanager.cfg"},
	},
	{
		ID: "scripts", Label: "Scripts (Export.lua, hooks)", Default: true,
		Paths: []string{"Scripts"},
	},
	{
		ID: "kneeboard", Label: "Kneeboard", Default: false, Large: true,
		Paths: []string{"Kneeboard"},
	},
	{
		ID: "missions", Label: "Missions", Default: false, Large: true,
		Paths: []string{"Missions"},
	},
	{
		ID: "mods", Label: "Mods", Default: false, Large: true,
		Paths: []string{"Mods", "Mods.disabled"},
	},
	{
		ID: "liveries", Label: "Liveries", Default: false, Large: true,
		Paths: []string{"Liveries"},
	},
}

// DefaultCategories returns the ids selected by default.
func DefaultCategories() []string {
	var ids []string
	for _, c := range Categories {
		if c.Default {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// Resolve maps category ids to categories. Empty input means "the defaults". An
// unknown id is an error rather than silently ignored, so a typo never produces
// a backup that is quietly missing a category.
func Resolve(ids []string) ([]Category, error) {
	if len(ids) == 0 {
		ids = DefaultCategories()
	}
	byID := map[string]Category{}
	for _, c := range Categories {
		byID[c.ID] = c
	}
	out := make([]Category, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		c, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown category %q (known: %s)", id, strings.Join(categoryIDs(), ", "))
		}
		seen[id] = true
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errors.New("no categories selected")
	}
	return out, nil
}

func categoryIDs() []string {
	ids := make([]string, len(Categories))
	for i, c := range Categories {
		ids[i] = c.ID
	}
	return ids
}

// Manifest describes one archive. It is written as manifest.json at the root.
type Manifest struct {
	Version    int       `json:"version"`
	CreatedAt  time.Time `json:"createdAt"`
	SavedGames string    `json:"savedGames,omitempty"`
	AppVersion string    `json:"appVersion,omitempty"`
	// Tag marks a scheduled archive ("auto"), so retention can prune only its
	// own archives and never a manual backup.
	Tag        string   `json:"tag,omitempty"`
	Categories []string `json:"categories"`
	// Aircraft narrows a control-mapping backup to selected folders. Empty
	// means every aircraft, which is also what older archives mean.
	Aircraft []string `json:"aircraft,omitempty"`
	Entries  int      `json:"entries"`
	Bytes    int64    `json:"bytes"`
}

// Archive is the metadata of a stored backup.
type Archive struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	CreatedAt  time.Time `json:"createdAt"`
	Categories []string  `json:"categories"`
	Aircraft   []string  `json:"aircraft,omitempty"`
	Entries    int       `json:"entries"`
	Bytes      int64     `json:"bytes"`
	AppVersion string    `json:"appVersion,omitempty"`
	Tag        string    `json:"tag,omitempty"`
}

const manifestName = "manifest.json"
const filesPrefix = "files/"

// Restore size ceilings, to bound a zip bomb: a small archive that inflates
// without limit. Well above a real profile (bindings and scripts are kilobytes;
// kneeboard/mods are the large categories).
const (
	maxEntryBytes   = 2 << 30 // 2 GiB per entry
	maxRestoreBytes = 8 << 30 // 8 GiB total
)

// Create writes a new archive of the selected categories under outDir and returns
// its metadata. The archive name is timestamped, so repeated calls never clash.
func Create(savedGames, outDir string, ids []string, appVersion string) (Archive, error) {
	return CreateTagged(savedGames, outDir, ids, appVersion, "")
}

// CreateTagged is Create with a tag recorded in the manifest ("auto" for a
// scheduled backup). Retention only prunes tagged archives.
func CreateTagged(savedGames, outDir string, ids []string, appVersion, tag string) (Archive, error) {
	cats, err := Resolve(ids)
	if err != nil {
		return Archive{}, err
	}
	if savedGames == "" {
		return Archive{}, errors.New("DCS Saved Games folder not found")
	}
	if info, err := os.Stat(savedGames); err != nil || !info.IsDir() {
		return Archive{}, fmt.Errorf("the Saved Games folder %q is not a directory", savedGames)
	}
	if outDir == "" {
		return Archive{}, errors.New("no output directory for the backup")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return Archive{}, err
	}

	name := archiveName("backup", tag)
	path := filepath.Join(outDir, name)
	if err := createTo(savedGames, path, cats, appVersion, tag); err != nil {
		return Archive{}, err
	}
	return readArchive(path)
}

// archiveName keeps the historical names for manual archives and adds the tag
// before the timestamp for scheduled ones.
func archiveName(kind, tag string) string {
	tag = strings.TrimSpace(tag)
	switch {
	case kind == "mappings" && tag != "":
		return "dcsmanager-mappings-" + tag + "-" + time.Now().Format("20060102-150405") + ".zip"
	case kind == "mappings":
		return "dcsmanager-mappings-" + time.Now().Format("20060102-150405") + ".zip"
	case tag != "":
		return "dcsmanager-" + tag + "-" + time.Now().Format("20060102-150405") + ".zip"
	default:
		return "dcsmanager-backup-" + time.Now().Format("20060102-150405") + ".zip"
	}
}

// createTo writes the archive at a precise path. Restore uses it for the
// pre-restore safety copy, where the name must be predictable.
func createTo(savedGames, path string, cats []Category, appVersion, tag string) (err error) {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	// Clean up a half-written temp file on any failure.
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()

	zw := zip.NewWriter(f)
	var entries int
	var bytes int64

	for _, cat := range cats {
		for _, rel := range cat.Paths {
			src := filepath.Join(savedGames, filepath.FromSlash(rel))
			info, statErr := os.Lstat(src)
			if statErr != nil {
				continue // category path absent: skip, not an error
			}
			add := func(p string) error {
				relToSG, relErr := filepath.Rel(savedGames, p)
				if relErr != nil {
					return relErr
				}
				zipName := filesPrefix + cat.ID + "/" + filepath.ToSlash(relToSG)
				n, wErr := addFile(zw, p, zipName)
				if wErr != nil {
					return wErr
				}
				if n < 0 {
					return nil // skipped (e.g. a symlink or non-regular file)
				}
				entries++
				bytes += n
				return nil
			}
			if info.IsDir() {
				if wErr := filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
					if walkErr != nil {
						return walkErr
					}
					if d.IsDir() {
						return nil
					}
					// Never archive a symlink: os.Open follows it, so a link
					// planted under Saved Games (by a mod, a mission pack) could
					// pull any readable file on the machine into the archive.
					// WalkDir does not descend into directory symlinks, but a
					// file symlink is a leaf and would be read through.
					if d.Type()&os.ModeSymlink != 0 {
						return nil
					}
					return add(p)
				}); wErr != nil {
					return wErr
				}
			} else if info.Mode().IsRegular() {
				if addErr := add(src); addErr != nil {
					return addErr
				}
			}
		}
	}

	man := Manifest{
		Version:    1,
		CreatedAt:  time.Now().UTC(),
		SavedGames: filepath.Base(savedGames),
		AppVersion: appVersion,
		Tag:        tag,
		Categories: categoryIDsOf(cats),
		Entries:    entries,
		Bytes:      bytes,
	}
	if err = writeManifest(zw, man); err != nil {
		return err
	}
	if err = zw.Close(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func categoryIDsOf(cats []Category) []string {
	ids := make([]string, len(cats))
	for i, c := range cats {
		ids[i] = c.ID
	}
	return ids
}

// addFile copies one file into the zip and returns how many bytes were written.
func addFile(zw *zip.Writer, src, zipName string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return 0, err
	}
	// Belt and braces with the walker: os.Open already followed any symlink, so
	// check the opened descriptor's mode too. A skipped file returns -1 so the
	// caller does not count a bogus empty entry.
	if !info.Mode().IsRegular() {
		return -1, nil
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return 0, err
	}
	hdr.Name = zipName
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return 0, err
	}
	return io.Copy(w, in)
}

func writeManifest(zw *zip.Writer, man Manifest) error {
	w, err := zw.Create(manifestName)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(man)
}

// List returns the archives found in dir, newest first. A non-archive file is
// ignored rather than failing the whole listing.
func List(dir string) ([]Archive, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Archive{}, nil
		}
		return nil, err
	}
	var out []Archive
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		a, err := readArchive(path)
		if err != nil {
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// readArchive reads an archive's manifest, falling back to the file's own
// timestamp when the manifest is missing or unreadable.
func readArchive(path string) (Archive, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Archive{}, err
	}
	a := Archive{Name: filepath.Base(path), Path: path, CreatedAt: info.ModTime().UTC(), Bytes: info.Size()}

	zr, err := zip.OpenReader(path)
	if err != nil {
		return Archive{}, fmt.Errorf("not a zip archive: %w", err)
	}
	defer zr.Close()

	var man Manifest
	haveManifest := false
	aircraft := map[string]bool{}
	for _, f := range zr.File {
		if f.Name == manifestName {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			decErr := json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&man)
			rc.Close()
			haveManifest = decErr == nil
			continue
		}
		// Older mapping archives do not list their aircraft in the manifest.
		// Deriving the folders from the entries lets the UI offer a filtered
		// restore even for those archives.
		if name, ok := aircraftOfEntry(f.Name); ok {
			aircraft[name] = true
		}
	}
	if haveManifest {
		a.CreatedAt = man.CreatedAt
		a.Categories = man.Categories
		a.Aircraft = man.Aircraft
		a.Entries = man.Entries
		a.AppVersion = man.AppVersion
		a.Tag = man.Tag
	}
	if len(a.Aircraft) == 0 && len(aircraft) > 0 {
		for name := range aircraft {
			a.Aircraft = append(a.Aircraft, name)
		}
		sort.Slice(a.Aircraft, func(i, j int) bool {
			return strings.ToLower(a.Aircraft[i]) < strings.ToLower(a.Aircraft[j])
		})
	}
	return a, nil
}

// aircraftOfEntry extracts the aircraft folder from a mapping archive entry:
// files/input/Config/Input/<aircraft>/...
func aircraftOfEntry(name string) (string, bool) {
	const prefix = filesPrefix + "input/Config/Input/"
	if !strings.HasPrefix(name, prefix) {
		return "", false
	}
	rest := name[len(prefix):]
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return "", false
	}
	return rest[:slash], true
}

// CategoriesOf reads an archive's manifest categories without listing the whole
// backup directory. It is used by the restore guard that protects mappings.
func CategoriesOf(path string) ([]string, error) {
	a, err := readArchive(path)
	if err != nil {
		return nil, err
	}
	return a.Categories, nil
}

// RestoreResult reports what a restore did (or would do, on a dry run).
type RestoreResult struct {
	Files        int    `json:"files"`
	DryRun       bool   `json:"dryRun"`
	SafetyBackup string `json:"safetyBackup,omitempty"`
}

// RestoreOptions narrows a restore. The zero value restores the whole archive,
// which is what the profile restore and older clients expect.
type RestoreOptions struct {
	DryRun bool
	// Aircraft limits a control-mapping restore to the selected Config\Input
	// folders. Empty restores every folder. Root files such as disabled.lua are
	// deliberately excluded when the filter is set.
	Aircraft []string
}

// Restore extracts an archive back into the Saved Games folder.
//
// Safety first, because this overwrites live DCS files:
//   - only entries under files/ are considered, and every target is checked to
//     stay inside Saved Games (no "../", no absolute path from the archive);
//   - before writing anything, the current state of the archive's categories is
//     itself saved beside the archive as a .prerestore.zip, so a wrong restore
//     can be undone;
//   - a dry run reports the file count without touching the disk.
func Restore(archivePath, savedGames string, dryRun bool) (RestoreResult, error) {
	return RestoreWithOptions(archivePath, savedGames, RestoreOptions{DryRun: dryRun})
}

// RestoreWithOptions is Restore with an optional aircraft filter.
func RestoreWithOptions(archivePath, savedGames string, opts RestoreOptions) (RestoreResult, error) {
	dryRun := opts.DryRun
	if savedGames == "" {
		return RestoreResult{}, errors.New("DCS Saved Games folder not found")
	}
	if info, err := os.Lstat(archivePath); err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return RestoreResult{}, errors.New("archive not found or not a regular file")
	}
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return RestoreResult{}, err
	}
	defer zr.Close()

	var man Manifest
	for _, f := range zr.File {
		if f.Name != manifestName {
			continue
		}
		rc, oErr := f.Open()
		if oErr == nil {
			_ = json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&man)
			rc.Close()
		}
		break
	}

	filter, err := normalizeAircraftFilter(opts.Aircraft)
	if err != nil {
		return RestoreResult{}, err
	}
	if len(filter) > 0 && !manifestHasCategory(man.Categories, "input") {
		return RestoreResult{}, errors.New("this archive has no control mappings")
	}
	matched := map[string]bool{}

	type target struct {
		src  *zip.File
		dest string
	}
	var targets []target
	root := filepath.Clean(savedGames)
	var totalUncompressed int64

	for _, f := range zr.File {
		if f.Name == manifestName {
			continue
		}
		if !strings.HasPrefix(f.Name, filesPrefix) {
			continue // ignore anything unexpected at the archive root
		}
		// A symlink entry must never be written: extracting it would create a
		// link inside Saved Games that a later restore (or DCS) follows outside
		// it. A directory entry is skipped — directories are created as needed.
		if f.Mode()&os.ModeSymlink != 0 {
			return RestoreResult{}, fmt.Errorf("refusing symlink entry %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		rest := strings.TrimPrefix(f.Name, filesPrefix)
		slash := strings.IndexByte(rest, '/')
		if slash <= 0 || slash == len(rest)-1 {
			return RestoreResult{}, fmt.Errorf("malformed entry %q", f.Name)
		}
		rel := rest[slash+1:] // drop the category segment
		if len(filter) > 0 {
			name, ok := matchAircraftEntry(rel, filter)
			if !ok {
				continue
			}
			matched[strings.ToLower(name)] = true
		}
		dest := filepath.Join(root, filepath.FromSlash(rel))
		// Path-traversal guard: the resolved target must stay under Saved Games.
		if dest != root && !strings.HasPrefix(dest, root+string(os.PathSeparator)) {
			return RestoreResult{}, fmt.Errorf("refusing entry outside Saved Games: %q", f.Name)
		}
		// A zip bomb is a small archive that inflates without bound. Refuse an
		// entry, or a total, past a generous ceiling well above a real profile.
		if f.UncompressedSize64 > maxEntryBytes {
			return RestoreResult{}, fmt.Errorf("refusing oversized entry %q (%d bytes)", f.Name, f.UncompressedSize64)
		}
		totalUncompressed += int64(f.UncompressedSize64)
		if totalUncompressed > maxRestoreBytes {
			return RestoreResult{}, fmt.Errorf("archive expands past the %d byte limit", int64(maxRestoreBytes))
		}
		targets = append(targets, target{src: f, dest: dest})
	}
	for name := range filter {
		if !matched[strings.ToLower(name)] {
			return RestoreResult{}, fmt.Errorf("aircraft %q not found in the archive", name)
		}
	}

	res := RestoreResult{Files: len(targets), DryRun: dryRun}
	if dryRun || len(targets) == 0 {
		return res, nil
	}

	// Safety copy of what is about to be overwritten. It is mandatory: a restore
	// replaces live DCS files, and continuing without the ability to go back would
	// leave the user worse off than before, with no way to undo. An archive that
	// declares no category (so nothing to back up) is the only case it is skipped.
	if len(man.Categories) > 0 {
		safety := strings.TrimSuffix(archivePath, ".zip") + ".prerestore.zip"
		cats, sErr := Resolve(man.Categories)
		if sErr != nil {
			return res, fmt.Errorf("refusing to restore: cannot resolve the backup categories: %w", sErr)
		}
		if cErr := createTo(savedGames, safety, cats, man.AppVersion, ""); cErr != nil {
			return res, fmt.Errorf("refusing to restore: the safety backup failed: %w", cErr)
		}
		res.SafetyBackup = safety
	}

	for _, t := range targets {
		if err := os.MkdirAll(filepath.Dir(t.dest), 0o755); err != nil {
			return res, err
		}
		if err := extractFile(t.src, t.dest); err != nil {
			return res, err
		}
	}
	return res, nil
}

// normalizeAircraftFilter validates the folder names accepted by a filtered
// mappings restore and returns them keyed by lower-case name.
func normalizeAircraftFilter(names []string) (map[string]string, error) {
	filter := map[string]string{}
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if name == "." || name == ".." || strings.ContainsAny(name, `/\:`) {
			return nil, fmt.Errorf("invalid aircraft folder %q", raw)
		}
		if len(filter) >= 200 {
			return nil, errors.New("too many aircraft folders (200 maximum)")
		}
		filter[strings.ToLower(name)] = name
	}
	return filter, nil
}

// matchAircraftEntry reports whether a zip entry belongs to one of the selected
// Config\Input\<aircraft>\ folders. Root files directly under Config\Input are
// excluded: they are global bindings, not aircraft-specific ones.
func matchAircraftEntry(rel string, filter map[string]string) (string, bool) {
	clean := strings.ReplaceAll(rel, "\\", "/")
	const prefix = "config/input/"
	if !strings.HasPrefix(strings.ToLower(clean), prefix) {
		return "", false
	}
	rest := clean[len(prefix):]
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return "", false
	}
	name, ok := filter[strings.ToLower(rest[:slash])]
	return name, ok
}

func manifestHasCategory(categories []string, want string) bool {
	for _, category := range categories {
		if strings.EqualFold(category, want) {
			return true
		}
	}
	return false
}

func extractFile(f *zip.File, dest string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	// Ignore the archive's mode on purpose: it is attacker-controlled, and a
	// restore has no reason to make anything inside Saved Games setuid or
	// executable. A fixed 0o644 keeps the extracted profile ordinary.
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	// Bound the copy as well, in case the declared size lied.
	if _, err := io.Copy(out, io.LimitReader(rc, maxEntryBytes+1)); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
