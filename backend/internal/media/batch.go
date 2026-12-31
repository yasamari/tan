package media

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/storage"
)

const MaxBatchImageIDs = 500

func normalizeBatchImageIDs(ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: image_ids must not be empty", ErrInvalidBatch)
	}
	if len(ids) > MaxBatchImageIDs {
		return nil, fmt.Errorf("%w: at most %d image_ids are allowed per batch", ErrInvalidBatch, MaxBatchImageIDs)
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			return nil, fmt.Errorf("%w: image_ids contains nil uuid", ErrInvalidBatch)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

// SetFavorite marks or unmarks a single active image as a favorite.
func (s *ImageService) SetFavorite(ctx context.Context, imageID uuid.UUID, favorite bool) (*time.Time, error) {
	ts, err := s.repo.SetImageFavorite(ctx, imageID, favorite)
	if err != nil {
		return nil, mapNotFoundDirect(err)
	}
	return ts, nil
}

// BatchSetFavorite marks or unmarks multiple active images as favorites.
func (s *ImageService) BatchSetFavorite(ctx context.Context, imageIDs []uuid.UUID, favorite bool) (int64, error) {
	uniqueIDs, err := normalizeBatchImageIDs(imageIDs)
	if err != nil {
		return 0, err
	}
	return s.repo.BatchSetImageFavorite(ctx, uniqueIDs, favorite)
}

// BatchTrashImages soft-deletes multiple active images by moving them to the trash.
func (s *ImageService) BatchTrashImages(ctx context.Context, imageIDs []uuid.UUID) (int64, error) {
	uniqueIDs, err := normalizeBatchImageIDs(imageIDs)
	if err != nil {
		return 0, err
	}
	return s.repo.BatchTrashImages(ctx, uniqueIDs, db.DeletedReasonManual)
}

// BatchRestoreImages restores multiple trashed images back to the active library,
// enqueuing validation/tagging for any auto-rejected items.
func (s *ImageService) BatchRestoreImages(ctx context.Context, imageIDs []uuid.UUID) (int64, error) {
	uniqueIDs, err := normalizeBatchImageIDs(imageIDs)
	if err != nil {
		return 0, err
	}

	var restoredCount int64
	restoreFn := func(ctx context.Context) error {
		records, err := s.repo.BatchRestoreImagesWithReasons(ctx, uniqueIDs)
		if err != nil {
			return err
		}
		restoredCount = int64(len(records))
		if s.validationEnqueuer != nil {
			for _, rec := range records {
				wasAutoRejected := rec.PreviousReason == db.DeletedReasonValidationReal ||
					rec.PreviousReason == db.DeletedReasonValidationNotPainting
				if wasAutoRejected {
					if err := s.validationEnqueuer.EnqueueValidateImage(ctx, rec.ID, true); err != nil {
						return fmt.Errorf("enqueue post-restore validation/tagging for %s: %w", rec.ID, err)
					}
				}
			}
		}
		return nil
	}
	if s.tx != nil {
		if err := s.tx.RunInTx(ctx, restoreFn); err != nil {
			return 0, err
		}
		return restoredCount, nil
	}
	if err := restoreFn(ctx); err != nil {
		return 0, err
	}
	return restoredCount, nil
}

// BatchPermanentlyDeleteImages permanently deletes multiple trashed images and cleans up their storage blobs.
func (s *ImageService) BatchPermanentlyDeleteImages(ctx context.Context, imageIDs []uuid.UUID) (int64, error) {
	uniqueIDs, err := normalizeBatchImageIDs(imageIDs)
	if err != nil {
		return 0, err
	}
	deletedCount, paths, err := s.repo.BatchDeleteTrashedImages(ctx, uniqueIDs)
	if err != nil {
		return 0, err
	}
	s.deleteAndAckBlobs(ctx, paths)
	return deletedCount, nil
}

// BatchRetagImages enqueues Danbooru tagging jobs for active images in imageIDs
// (or variant generation jobs when preview variants have not been rendered yet).
func (s *ImageService) BatchRetagImages(ctx context.Context, imageIDs []uuid.UUID) (int64, error) {
	uniqueIDs, err := normalizeBatchImageIDs(imageIDs)
	if err != nil {
		return 0, err
	}
	if s.tagEnqueuer == nil && s.enqueuer == nil {
		return 0, errors.New("job enqueuer is unavailable")
	}

	activeMap, err := s.repo.ListImagesByIDs(ctx, uniqueIDs)
	if err != nil {
		return 0, err
	}
	if len(activeMap) == 0 {
		return 0, nil
	}

	activeIDs := make([]uuid.UUID, 0, len(activeMap))
	for _, id := range uniqueIDs {
		if _, ok := activeMap[id]; ok {
			activeIDs = append(activeIDs, id)
		}
	}

	variantsByID, err := s.repo.ListImageVariantsByImageIDs(ctx, activeIDs)
	if err != nil {
		return 0, err
	}

	var enqueued int64
	enqueueFn := func(ctx context.Context) error {
		for _, id := range activeIDs {
			hasPreview := false
			for _, v := range variantsByID[id] {
				if v.Kind == db.VariantKindPreview {
					hasPreview = true
					break
				}
			}
			if hasPreview && s.tagEnqueuer != nil {
				if err := s.tagEnqueuer.EnqueueTagImage(ctx, id); err != nil {
					return err
				}
				enqueued++
			} else if s.enqueuer != nil {
				if err := s.enqueuer.EnqueueImageVariants(ctx, id); err != nil {
					return err
				}
				enqueued++
			}
		}
		return nil
	}
	if s.tx != nil {
		if err := s.tx.RunInTx(ctx, enqueueFn); err != nil {
			return 0, err
		}
		return enqueued, nil
	}
	if err := enqueueFn(ctx); err != nil {
		return enqueued, err
	}
	return enqueued, nil
}

// PrepareImagesArchive resolves and orders active images for a batch ZIP download before response headers are committed.
func (s *ImageService) PrepareImagesArchive(ctx context.Context, imageIDs []uuid.UUID) ([]ArchiveEntry, error) {
	uniqueIDs, err := normalizeBatchImageIDs(imageIDs)
	if err != nil {
		return nil, err
	}
	activeMap, err := s.repo.ListImagesByIDs(ctx, uniqueIDs)
	if err != nil {
		return nil, err
	}
	entries := make([]ArchiveEntry, 0, len(activeMap))
	for _, id := range uniqueIDs {
		img, ok := activeMap[id]
		if !ok || img == nil {
			continue
		}
		entries = append(entries, ArchiveEntry{
			ID:               img.ID,
			OriginalFilename: img.OriginalFilename,
			StoragePath:      img.StoragePath,
			CreatedAt:        img.CreatedAt.UTC(),
		})
	}
	if len(entries) == 0 {
		return nil, ErrNotFound
	}
	return entries, nil
}

// WriteImagesZip streams original image files into w as an uncompressed (zip.Store) ZIP archive
// with deduplicated, path-traversal-safe UTF-8 entry names.
func (s *ImageService) WriteImagesZip(ctx context.Context, w io.Writer, entries []ArchiveEntry) error {
	zw := zip.NewWriter(w)
	usedNames := make(map[string]int, len(entries))

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			_ = zw.Close()
			return err
		}

		reader, err := s.store.Open(entry.StoragePath)
		if err != nil {
			if errors.Is(err, storage.ErrBlobNotFound) {
				if s.logger != nil {
					s.logger.Warn("skipping missing blob during batch zip download", "image_id", entry.ID, "path", entry.StoragePath)
				}
				continue
			}
			_ = zw.Close()
			return fmt.Errorf("open image blob %s: %w", entry.ID, err)
		}

		entryName := uniqueZipEntryName(entry.OriginalFilename, filepath.Ext(entry.StoragePath), usedNames)
		modTime := entry.CreatedAt
		if modTime.IsZero() {
			modTime = time.Now().UTC()
		}
		header := &zip.FileHeader{
			Name:     entryName,
			Method:   zip.Store,
			Modified: modTime,
		}
		fw, err := zw.CreateHeader(header)
		if err != nil {
			_ = reader.Close()
			_ = zw.Close()
			return fmt.Errorf("create zip entry %q: %w", entryName, err)
		}

		_, copyErr := io.Copy(fw, reader)
		_ = reader.Close()
		if copyErr != nil {
			_ = zw.Close()
			return fmt.Errorf("stream zip entry %q: %w", entryName, copyErr)
		}
	}

	return zw.Close()
}

func uniqueZipEntryName(rawFilename, fallbackExt string, usedNames map[string]int) string {
	safeBase := sanitizeFilename(rawFilename, fallbackExt)
	// Replace any remaining control characters or colons for cross-platform archive extraction safety.
	safeBase = strings.Map(func(r rune) rune {
		if r < 0x20 || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return '_'
		}
		return r
	}, safeBase)
	if safeBase == "" || safeBase == "." || safeBase == ".." {
		safeBase = "untitled" + fallbackExt
	}

	lowerKey := strings.ToLower(safeBase)
	if usedNames[lowerKey] == 0 {
		usedNames[lowerKey] = 1
		return safeBase
	}

	ext := filepath.Ext(safeBase)
	stem := strings.TrimSuffix(safeBase, ext)
	for seq := usedNames[lowerKey] + 1; ; seq++ {
		candidate := fmt.Sprintf("%s (%d)%s", stem, seq, ext)
		candKey := strings.ToLower(candidate)
		if usedNames[candKey] == 0 {
			usedNames[lowerKey] = seq
			usedNames[candKey] = 1
			return candidate
		}
	}
}
