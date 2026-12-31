package testutil

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

var (
	_ db.ImageRepository = (*MemoryImageRepo)(nil)
	_ db.Transactor      = (*MemoryImageRepo)(nil)
)

// MemoryImageRepo is an in-memory thread-safe db.ImageRepository fake for tests.
type MemoryImageRepo struct {
	mu        sync.Mutex
	images    map[uuid.UUID]*db.Image
	order     []uuid.UUID
	variants  map[uuid.UUID]map[string]db.ImageVariant
	tagRepo   *MemoryTagRepo
	Err       error
}

// NewMemoryImageRepo initializes an empty MemoryImageRepo.
func NewMemoryImageRepo() *MemoryImageRepo {
	return &MemoryImageRepo{
		images:    make(map[uuid.UUID]*db.Image),
		variants:  make(map[uuid.UUID]map[string]db.ImageVariant),
	}
}

// AttachTagRepo links a MemoryTagRepo so tag/embedding queries work across both fakes.
func (m *MemoryImageRepo) AttachTagRepo(tagRepo *MemoryTagRepo) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tagRepo = tagRepo
}

// Images returns copies of all stored image records in insertion order.
func (m *MemoryImageRepo) Images() []*db.Image {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*db.Image, 0, len(m.order))
	for _, id := range m.order {
		if img, ok := m.images[id]; ok {
			cp := *img
			out = append(out, &cp)
		}
	}
	return out
}

func (m *MemoryImageRepo) CreateImage(_ context.Context, img *db.Image) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	cp := *img
	if _, exists := m.images[img.ID]; !exists {
		m.order = append(m.order, img.ID)
	}
	m.images[img.ID] = &cp
	return nil
}

func (m *MemoryImageRepo) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return err
	}
	snapshotImages := make(map[uuid.UUID]*db.Image, len(m.images))
	for k, v := range m.images {
		cp := *v
		snapshotImages[k] = &cp
	}
	snapshotOrder := append([]uuid.UUID(nil), m.order...)
	m.mu.Unlock()

	if err := fn(ctx); err != nil {
		m.mu.Lock()
		m.images = snapshotImages
		m.order = snapshotOrder
		m.mu.Unlock()
		return err
	}
	return nil
}

func (m *MemoryImageRepo) GetImageByID(_ context.Context, id uuid.UUID) (*db.Image, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	img, ok := m.images[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *img
	return &cp, nil
}

func (m *MemoryImageRepo) ListImagesByIDs(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]*db.Image, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[uuid.UUID]*db.Image, len(ids))
	for _, id := range ids {
		if img, ok := m.images[id]; ok && img != nil && img.DeletedAt == nil {
			cp := *img
			out[id] = &cp
		}
	}
	return out, nil
}

func (m *MemoryImageRepo) UpdateImageThumbHash(_ context.Context, imageID uuid.UUID, thumbHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	img, ok := m.images[imageID]
	if !ok {
		return db.ErrNotFound
	}
	th := thumbHash
	img.ThumbHash = &th
	return nil
}

func (m *MemoryImageRepo) UpsertImageVariant(_ context.Context, variant *db.ImageVariant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	byKind, ok := m.variants[variant.ImageID]
	if !ok {
		byKind = make(map[string]db.ImageVariant)
		m.variants[variant.ImageID] = byKind
	}
	byKind[variant.Kind] = *variant
	return nil
}

func (m *MemoryImageRepo) GetImageVariant(_ context.Context, imageID uuid.UUID, kind string) (*db.ImageVariant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	byKind := m.variants[imageID]
	if byKind == nil {
		return nil, db.ErrNotFound
	}
	v, ok := byKind[kind]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := v
	return &cp, nil
}

func (m *MemoryImageRepo) ListImageVariants(_ context.Context, imageID uuid.UUID) ([]db.ImageVariant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listImageVariantsLocked(imageID), nil
}

func (m *MemoryImageRepo) ListImageVariantsByImageIDs(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]db.ImageVariant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[uuid.UUID][]db.ImageVariant, len(ids))
	for _, id := range ids {
		if vars := m.listImageVariantsLocked(id); len(vars) > 0 {
			out[id] = vars
		}
	}
	return out, nil
}

func (m *MemoryImageRepo) listImageVariantsLocked(imageID uuid.UUID) []db.ImageVariant {
	byKind := m.variants[imageID]
	out := make([]db.ImageVariant, 0, len(byKind))
	for _, v := range byKind {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Kind < out[j].Kind
	})
	return out
}

func (m *MemoryImageRepo) sortedIDsLocked() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(m.images))
	for id, img := range m.images {
		if img == nil || img.DeletedAt != nil {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return ids[i].String() < ids[j].String()
	})
	return ids
}

func (m *MemoryImageRepo) ListImageIDsMissingVariants(_ context.Context, requiredKinds []string, minSpecVersion int, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if len(requiredKinds) == 0 {
		return nil, nil
	}
	if minSpecVersion <= 0 {
		minSpecVersion = 1
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	var ids []uuid.UUID
	for _, id := range m.sortedIDsLocked() {
		if afterID != nil && *afterID != uuid.Nil && id.String() <= afterID.String() {
			continue
		}
		byKind := m.variants[id]
		img := m.images[id]
		missing := img == nil || img.ThumbHash == nil || *img.ThumbHash == ""
		if !missing {
			for _, k := range requiredKinds {
				v, ok := byKind[k]
				specVer := v.SpecVersion
				if specVer <= 0 {
					specVer = 1
				}
				if !ok || specVer < minSpecVersion {
					missing = true
					break
				}
			}
		}
		if missing {
			ids = append(ids, id)
			if limit > 0 && len(ids) >= limit {
				break
			}
		}
	}
	return ids, nil
}

func (m *MemoryImageRepo) ListAllImageIDs(_ context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	var ids []uuid.UUID
	for _, id := range m.sortedIDsLocked() {
		if afterID != nil && *afterID != uuid.Nil && id.String() <= afterID.String() {
			continue
		}
		ids = append(ids, id)
		if limit > 0 && len(ids) >= limit {
			break
		}
	}
	return ids, nil
}

func (m *MemoryImageRepo) GetImageFilenamesByIDs(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[uuid.UUID]string, len(ids))
	for _, id := range ids {
		if img, ok := m.images[id]; ok {
			out[id] = img.OriginalFilename
		}
	}
	return out, nil
}

func (m *MemoryImageRepo) ListLibraryImages(ctx context.Context, filter db.LibraryFilter) (*db.LibraryPage, error) {
	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return nil, err
	}
	tagRepo := m.tagRepo
	imgs := make([]*db.Image, 0, len(m.images))
	for _, img := range m.images {
		if img.DeletedAt != nil {
			continue
		}
		cp := *img
		imgs = append(imgs, &cp)
	}
	variantsCopy := make(map[uuid.UUID]map[string]db.ImageVariant, len(m.variants))
	for imgID, byKind := range m.variants {
		cpMap := make(map[string]db.ImageVariant, len(byKind))
		for k, v := range byKind {
			cpMap[k] = v
		}
		variantsCopy[imgID] = cpMap
	}
	m.mu.Unlock()

	limit := filter.Limit
	if limit <= 0 {
		limit = 60
	}
	if limit > 120 {
		limit = 120
	}
	sortMode := filter.Sort
	if sortMode == "" {
		sortMode = db.LibrarySortNewest
	}
	taggedMode := filter.Tagged
	if taggedMode == "" {
		taggedMode = db.LibraryTaggedAll
	}

	reqTags := make([]string, 0, len(filter.Tags))
	for _, t := range filter.Tags {
		if norm := db.NormalizeTagName(t); norm != "" {
			reqTags = append(reqTags, norm)
		}
	}
	exclTags := make(map[string]struct{}, len(filter.ExcludeTags))
	for _, t := range filter.ExcludeTags {
		if norm := db.NormalizeTagName(t); norm != "" {
			exclTags[norm] = struct{}{}
		}
	}
	q := strings.TrimSpace(filter.Query)
	qLower := strings.ToLower(q)
	qTag := strings.ToLower(strings.Join(strings.Fields(q), "_"))

	var matched []db.LibraryImageItem
	for _, img := range imgs {
		if filter.FavoritesOnly && img.FavoritedAt == nil {
			continue
		}
		var tags []db.ImageTagWithDetails
		if tagRepo != nil {
			var err error
			tags, err = tagRepo.ListImageTags(ctx, img.ID)
			if err != nil {
				return nil, err
			}
		}

		tagNames := make(map[string]struct{}, len(tags))
		for _, tg := range tags {
			tagNames[strings.ToLower(tg.Name)] = struct{}{}
		}

		ok := true
		for _, req := range reqTags {
			if _, has := tagNames[req]; !has {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}

		for excl := range exclTags {
			if _, has := tagNames[excl]; has {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}

		if taggedMode == db.LibraryTaggedOnly && len(tags) == 0 {
			continue
		}
		if taggedMode == db.LibraryTaggedUntagged && len(tags) > 0 {
			continue
		}

		if qLower != "" {
			matchedQuery := strings.Contains(strings.ToLower(img.OriginalFilename), qLower)
			if !matchedQuery {
				for _, tg := range tags {
					if strings.Contains(strings.ToLower(tg.Name), qTag) {
						matchedQuery = true
						break
					}
				}
			}
			if !matchedQuery {
				continue
			}
		}

		item := buildLibraryItem(img, variantsCopy[img.ID], tags)
		if filter.SafeMode && (item.Rating == nil || *item.Rating != db.SafeModeRating) {
			continue
		}
		matched = append(matched, item)
	}

	sortLibraryItems(matched, sortMode, filter.Seed)
	if filter.Cursor != nil && filter.Cursor.ID != uuid.Nil {
		filtered := matched[:0]
		for _, item := range matched {
			if matchesLibraryCursor(item, sortMode, filter.Seed, filter.Cursor) {
				filtered = append(filtered, item)
			}
		}
		matched = filtered
	}

	var nextCursor *db.LibraryCursor
	if len(matched) > limit {
		matched = matched[:limit]
		last := matched[len(matched)-1]
		effectivePostedAt := last.CreatedAt.UTC()
		if last.PostedAt != nil {
			effectivePostedAt = last.PostedAt.UTC()
		}
		effectiveFavoritedAt := time.Unix(0, 0).UTC()
		if last.FavoritedAt != nil {
			effectiveFavoritedAt = last.FavoritedAt.UTC()
		}
		var shuffleKey string
		if sortMode == db.LibrarySortShuffle {
			shuffleKey = db.ShuffleKey(filter.Seed, last.ID)
		}
		nextCursor = &db.LibraryCursor{
			ID:                   last.ID,
			CreatedAt:            last.CreatedAt.UTC(),
			EffectivePostedAt:    effectivePostedAt,
			EffectiveFavoritedAt: effectiveFavoritedAt,
			SizeBytes:            last.SizeBytes,
			OriginalFilename:     last.OriginalFilename,
			ShuffleKey:           shuffleKey,
		}
	}
	if matched == nil {
		matched = []db.LibraryImageItem{}
	}

	return &db.LibraryPage{
		Items:      matched,
		NextCursor: nextCursor,
	}, nil
}

func (m *MemoryImageRepo) ListLibraryItemsByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]db.LibraryImageItem, error) {
	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return nil, err
	}
	tagRepo := m.tagRepo
	imgs := make([]*db.Image, 0, len(ids))
	variantsCopy := make(map[uuid.UUID]map[string]db.ImageVariant, len(ids))
	for _, id := range ids {
		img, ok := m.images[id]
		if !ok || img == nil || img.DeletedAt != nil {
			continue
		}
		cp := *img
		imgs = append(imgs, &cp)
		if byKind := m.variants[id]; byKind != nil {
			cpMap := make(map[string]db.ImageVariant, len(byKind))
			for k, v := range byKind {
				cpMap[k] = v
			}
			variantsCopy[id] = cpMap
		}
	}
	m.mu.Unlock()

	out := make(map[uuid.UUID]db.LibraryImageItem, len(imgs))
	for _, img := range imgs {
		var tags []db.ImageTagWithDetails
		if tagRepo != nil {
			var err error
			tags, err = tagRepo.ListImageTags(ctx, img.ID)
			if err != nil {
				return nil, err
			}
		}
		out[img.ID] = buildLibraryItem(img, variantsCopy[img.ID], tags)
	}
	return out, nil
}

func (m *MemoryImageRepo) ListTrashedImages(ctx context.Context, filter db.TrashFilter) (*db.TrashPage, error) {
	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return nil, err
	}
	tagRepo := m.tagRepo
	imgs := make([]*db.Image, 0, len(m.images))
	for _, img := range m.images {
		if img.DeletedAt == nil {
			continue
		}
		cp := *img
		imgs = append(imgs, &cp)
	}
	variantsCopy := make(map[uuid.UUID]map[string]db.ImageVariant, len(m.variants))
	for imgID, byKind := range m.variants {
		cpMap := make(map[string]db.ImageVariant, len(byKind))
		for k, v := range byKind {
			cpMap[k] = v
		}
		variantsCopy[imgID] = cpMap
	}
	m.mu.Unlock()

	limit := filter.Limit
	if limit <= 0 {
		limit = 60
	}
	if limit > 120 {
		limit = 120
	}

	totalCount := int64(0)
	matched := make([]db.TrashImageItem, 0, len(imgs))
	for _, img := range imgs {
		reason := ""
		if img.DeletedReason != nil {
			reason = *img.DeletedReason
		}
		switch filter.Reason {
		case db.TrashReasonFilterManual:
			if reason != "" && reason != db.DeletedReasonManual {
				continue
			}
		case db.TrashReasonFilterAuto:
			if reason != db.DeletedReasonValidationReal && reason != db.DeletedReasonValidationNotPainting {
				continue
			}
		}
		totalCount++
		var tags []db.ImageTagWithDetails
		if tagRepo != nil {
			var err error
			tags, err = tagRepo.ListImageTags(ctx, img.ID)
			if err != nil {
				return nil, err
			}
		}
		matched = append(matched, db.TrashImageItem{
			LibraryImageItem: buildLibraryItem(img, variantsCopy[img.ID], tags),
			DeletedAt:        *img.DeletedAt,
			DeletedReason:    img.DeletedReason,
		})
	}

	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].DeletedAt.Equal(matched[j].DeletedAt) {
			return matched[i].DeletedAt.After(matched[j].DeletedAt)
		}
		return matched[i].ID.String() > matched[j].ID.String()
	})

	if filter.Cursor != nil && filter.Cursor.ID != uuid.Nil {
		filtered := matched[:0]
		for _, item := range matched {
			if !item.DeletedAt.Equal(filter.Cursor.DeletedAt) {
				if item.DeletedAt.Before(filter.Cursor.DeletedAt) {
					filtered = append(filtered, item)
				}
			} else if item.ID.String() < filter.Cursor.ID.String() {
				filtered = append(filtered, item)
			}
		}
		matched = filtered
	}

	var nextCursor *db.TrashCursor
	if len(matched) > limit {
		matched = matched[:limit]
		last := matched[len(matched)-1]
		nextCursor = &db.TrashCursor{
			ID:        last.ID,
			DeletedAt: last.DeletedAt.UTC(),
		}
	}

	return &db.TrashPage{
		Items:      matched,
		TotalCount: totalCount,
		NextCursor: nextCursor,
	}, nil
}

func (m *MemoryImageRepo) GetImageDetail(_ context.Context, id uuid.UUID) (*db.ImageDetailRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	img, ok := m.images[id]
	if !ok || img.DeletedAt != nil {
		return nil, db.ErrNotFound
	}
	return &db.ImageDetailRecord{
		Image:    *img,
		Variants: m.listImageVariantsLocked(id),
	}, nil
}

func (m *MemoryImageRepo) TrashImage(ctx context.Context, id uuid.UUID) error {
	return m.TrashImageWithReason(ctx, id, db.DeletedReasonManual)
}

func (m *MemoryImageRepo) TrashImageWithReason(_ context.Context, id uuid.UUID, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	img, ok := m.images[id]
	if !ok || img.DeletedAt != nil {
		return db.ErrNotFound
	}
	now := time.Now().UTC()
	if reason == "" {
		reason = db.DeletedReasonManual
	}
	r := reason
	img.DeletedAt = &now
	img.DeletedReason = &r
	return nil
}

func (m *MemoryImageRepo) RestoreImage(ctx context.Context, id uuid.UUID) error {
	_, err := m.RestoreImageWithReason(ctx, id)
	return err
}

func (m *MemoryImageRepo) RestoreImageWithReason(_ context.Context, id uuid.UUID) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return "", m.Err
	}
	img, ok := m.images[id]
	if !ok || img.DeletedAt == nil {
		return "", db.ErrNotFound
	}
	var prevReason string
	if img.DeletedReason != nil {
		prevReason = *img.DeletedReason
	}
	img.DeletedAt = nil
	img.DeletedReason = nil
	if prevReason == db.DeletedReasonValidationReal || prevReason == db.DeletedReasonValidationNotPainting {
		img.ValidationOverride = true
	}
	return prevReason, nil
}

func (m *MemoryImageRepo) GetImageBySHA256(_ context.Context, sha256 string) (*db.Image, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	for _, img := range m.images {
		if img.SHA256 == sha256 {
			cp := *img
			return &cp, nil
		}
	}
	return nil, db.ErrNotFound
}

func (m *MemoryImageRepo) GetImageByPostPage(_ context.Context, _ uuid.UUID, _ int) (*db.Image, error) {
	return nil, db.ErrNotFound
}

func (m *MemoryImageRepo) DeleteTrashedImage(_ context.Context, id uuid.UUID) ([]string, error) {
	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return nil, err
	}
	img, ok := m.images[id]
	if !ok || img.DeletedAt == nil {
		m.mu.Unlock()
		return nil, db.ErrNotFound
	}
	paths := []string{img.StoragePath}
	for _, v := range m.variants[id] {
		paths = append(paths, v.StoragePath)
	}
	delete(m.images, id)
	delete(m.variants, id)
	for i, oid := range m.order {
		if oid == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	tagRepo := m.tagRepo
	m.mu.Unlock()

	if tagRepo != nil {
		tagRepo.deleteImageData(id)
	}
	return paths, nil
}

func (m *MemoryImageRepo) ListDeletedBlobs(_ context.Context, _ int) ([]string, error) {
	return nil, nil
}

func (m *MemoryImageRepo) AckDeletedBlobs(_ context.Context, _ []string) error {
	return nil
}

func (m *MemoryImageRepo) EmptyTrash(_ context.Context) (int64, []string, error) {
	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return 0, nil, err
	}
	var ids []uuid.UUID
	var paths []string
	for id, img := range m.images {
		if img.DeletedAt == nil {
			continue
		}
		ids = append(ids, id)
		paths = append(paths, img.StoragePath)
		for _, v := range m.variants[id] {
			paths = append(paths, v.StoragePath)
		}
	}
	if len(ids) == 0 {
		m.mu.Unlock()
		return 0, nil, nil
	}
	idSet := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		idSet[id] = struct{}{}
		delete(m.images, id)
		delete(m.variants, id)
	}
	filteredOrder := m.order[:0]
	for _, oid := range m.order {
		if _, removed := idSet[oid]; !removed {
			filteredOrder = append(filteredOrder, oid)
		}
	}
	m.order = filteredOrder
	tagRepo := m.tagRepo
	m.mu.Unlock()

	if tagRepo != nil {
		for _, id := range ids {
			tagRepo.deleteImageData(id)
		}
	}
	return int64(len(ids)), paths, nil
}

func (m *MemoryImageRepo) PurgeExpiredTrash(_ context.Context, cutoff time.Time, onlyAutoRejected bool) (int64, []string, error) {
	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return 0, nil, err
	}
	var ids []uuid.UUID
	var paths []string
	for id, img := range m.images {
		if img.DeletedAt == nil || !img.DeletedAt.Before(cutoff) {
			continue
		}
		if onlyAutoRejected {
			if img.DeletedReason == nil || (*img.DeletedReason != db.DeletedReasonValidationReal && *img.DeletedReason != db.DeletedReasonValidationNotPainting) {
				continue
			}
		}
		ids = append(ids, id)
		paths = append(paths, img.StoragePath)
		for _, v := range m.variants[id] {
			paths = append(paths, v.StoragePath)
		}
	}
	idSet := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		idSet[id] = struct{}{}
		delete(m.images, id)
		delete(m.variants, id)
	}
	filteredOrder := m.order[:0]
	for _, oid := range m.order {
		if _, removed := idSet[oid]; !removed {
			filteredOrder = append(filteredOrder, oid)
		}
	}
	m.order = filteredOrder
	tagRepo := m.tagRepo
	m.mu.Unlock()
	if tagRepo != nil {
		for _, id := range ids {
			tagRepo.deleteImageData(id)
		}
	}
	return int64(len(ids)), paths, nil
}

func (m *MemoryImageRepo) DeleteImage(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return err
	}
	if _, ok := m.images[id]; !ok {
		m.mu.Unlock()
		return db.ErrNotFound
	}
	delete(m.images, id)
	delete(m.variants, id)
	for i, oid := range m.order {
		if oid == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	tagRepo := m.tagRepo
	m.mu.Unlock()

	if tagRepo != nil {
		tagRepo.deleteImageData(id)
	}
	return nil
}

func (m *MemoryImageRepo) ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int, safeMode bool) ([]db.SimilarImageItem, bool, error) {
	if limit <= 0 {
		limit = 16
	}
	if limit > 48 {
		limit = 48
	}

	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return nil, false, err
	}
	img, ok := m.images[imageID]
	if !ok || img.DeletedAt != nil {
		m.mu.Unlock()
		return nil, false, db.ErrNotFound
	}
	tagRepo := m.tagRepo
	imgs := make(map[uuid.UUID]*db.Image, len(m.images))
	for id, img := range m.images {
		if img.DeletedAt != nil {
			continue
		}
		cp := *img
		imgs[id] = &cp
	}
	variantsCopy := make(map[uuid.UUID]map[string]db.ImageVariant, len(m.variants))
	for imgID, byKind := range m.variants {
		cpMap := make(map[string]db.ImageVariant, len(byKind))
		for k, v := range byKind {
			cpMap[k] = v
		}
		variantsCopy[imgID] = cpMap
	}
	m.mu.Unlock()

	if tagRepo == nil {
		return []db.SimilarImageItem{}, false, nil
	}
	targetEmb, ok := tagRepo.GetEmbedding(imageID)
	if !ok {
		return []db.SimilarImageItem{}, false, nil
	}
	targetVec := parseVectorLiteral(targetEmb.Embedding)
	if len(targetVec) == 0 {
		return []db.SimilarImageItem{}, false, nil
	}

	allEmbs := tagRepo.allEmbeddings()
	results := make([]db.SimilarImageItem, 0, len(allEmbs))
	for otherID, emb := range allEmbs {
		if otherID == imageID {
			continue
		}
		img, exists := imgs[otherID]
		if !exists {
			continue
		}
		otherVec := parseVectorLiteral(emb.Embedding)
		if len(otherVec) != len(targetVec) {
			continue
		}
		tags, err := tagRepo.ListImageTags(ctx, otherID)
		if err != nil {
			return nil, false, err
		}
		libItem := buildLibraryItem(img, variantsCopy[otherID], tags)
		if safeMode && (libItem.Rating == nil || *libItem.Rating != db.SafeModeRating) {
			continue
		}
		sim := cosineSimilarity(targetVec, otherVec)
		results = append(results, db.SimilarImageItem{
			LibraryImageItem: libItem,
			Similarity:       sim,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Similarity != results[j].Similarity {
			return results[i].Similarity > results[j].Similarity
		}
		return results[i].ID.String() > results[j].ID.String()
	})
	if len(results) > limit {
		results = results[:limit]
	}
	return results, true, nil
}

func buildLibraryItem(img *db.Image, byKind map[string]db.ImageVariant, tags []db.ImageTagWithDetails) db.LibraryImageItem {
	var thumbHash *string
	if img.ThumbHash != nil {
		cp := *img.ThumbHash
		thumbHash = &cp
	}
	var favoritedAt *time.Time
	if img.FavoritedAt != nil {
		cp := *img.FavoritedAt
		favoritedAt = &cp
	}
	item := db.LibraryImageItem{
		ID:               img.ID,
		OriginalFilename: img.OriginalFilename,
		MimeType:         img.MimeType,
		SizeBytes:        img.SizeBytes,
		Width:            img.Width,
		Height:           img.Height,
		ThumbHash:        thumbHash,
		PostedAt:         img.PostedAt,
		FavoritedAt:      favoritedAt,
		CreatedAt:        img.CreatedAt,
		TagCount:         len(tags),
	}
	if thumb, ok := byKind[db.VariantKindThumbnail]; ok {
		item.HasThumbnail = true
		w, h := thumb.Width, thumb.Height
		item.ThumbnailWidth = &w
		item.ThumbnailHeight = &h
	}
	if _, ok := byKind[db.VariantKindPreview]; ok {
		item.HasPreview = true
	}

	var bestRating *db.ImageTagWithDetails
	for i := range tags {
		tg := &tags[i]
		if tg.Category != db.TagCategoryRating {
			continue
		}
		if bestRating == nil {
			bestRating = tg
			continue
		}
		tgManual := tg.Source == db.TagSourceManualAdded
		bestManual := bestRating.Source == db.TagSourceManualAdded
		if tgManual != bestManual {
			if tgManual {
				bestRating = tg
			}
			continue
		}
		var tgConf, bestConf float32
		if tg.Confidence != nil {
			tgConf = *tg.Confidence
		}
		if bestRating.Confidence != nil {
			bestConf = *bestRating.Confidence
		}
		if tgConf != bestConf {
			if tgConf > bestConf {
				bestRating = tg
			}
			continue
		}
		if tg.Name < bestRating.Name {
			bestRating = tg
		}
	}
	if bestRating != nil {
		name := bestRating.Name
		item.Rating = &name
	}
	return item
}

func effectivePostedAt(item db.LibraryImageItem) time.Time {
	if item.PostedAt != nil {
		return *item.PostedAt
	}
	return item.CreatedAt
}

func effectiveFavoritedAt(item db.LibraryImageItem) time.Time {
	if item.FavoritedAt != nil {
		return item.FavoritedAt.UTC()
	}
	return time.Unix(0, 0).UTC()
}

func sortLibraryItems(items []db.LibraryImageItem, sortMode, seed string) {
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch sortMode {
		case db.LibrarySortOldest:
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.Before(b.CreatedAt)
			}
			return a.ID.String() < b.ID.String()
		case db.LibrarySortPostedNewest:
			pa, pb := effectivePostedAt(a), effectivePostedAt(b)
			if !pa.Equal(pb) {
				return pa.After(pb)
			}
			return a.ID.String() > b.ID.String()
		case db.LibrarySortPostedOldest:
			pa, pb := effectivePostedAt(a), effectivePostedAt(b)
			if !pa.Equal(pb) {
				return pa.Before(pb)
			}
			return a.ID.String() < b.ID.String()
		case db.LibrarySortFavoritedNewest:
			fa, fb := effectiveFavoritedAt(a), effectiveFavoritedAt(b)
			if !fa.Equal(fb) {
				return fa.After(fb)
			}
			return a.ID.String() > b.ID.String()
		case db.LibrarySortLargest:
			if a.SizeBytes != b.SizeBytes {
				return a.SizeBytes > b.SizeBytes
			}
			return a.ID.String() > b.ID.String()
		case db.LibrarySortFilename:
			if a.OriginalFilename != b.OriginalFilename {
				return a.OriginalFilename < b.OriginalFilename
			}
			return a.ID.String() < b.ID.String()
		case db.LibrarySortShuffle:
			ka, kb := db.ShuffleKey(seed, a.ID), db.ShuffleKey(seed, b.ID)
			if ka != kb {
				return ka < kb
			}
			return a.ID.String() < b.ID.String()
		default:
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.After(b.CreatedAt)
			}
			return a.ID.String() > b.ID.String()
		}
	})
}

func matchesLibraryCursor(item db.LibraryImageItem, sortMode, seed string, cursor *db.LibraryCursor) bool {
	cursorPosted := cursor.EffectivePostedAt
	if cursorPosted.IsZero() {
		cursorPosted = cursor.CreatedAt
	}
	switch sortMode {
	case db.LibrarySortOldest:
		if !item.CreatedAt.Equal(cursor.CreatedAt) {
			return item.CreatedAt.After(cursor.CreatedAt)
		}
		return item.ID.String() > cursor.ID.String()
	case db.LibrarySortPostedNewest:
		pi := effectivePostedAt(item)
		if !pi.Equal(cursorPosted) {
			return pi.Before(cursorPosted)
		}
		return item.ID.String() < cursor.ID.String()
	case db.LibrarySortPostedOldest:
		pi := effectivePostedAt(item)
		if !pi.Equal(cursorPosted) {
			return pi.After(cursorPosted)
		}
		return item.ID.String() > cursor.ID.String()
	case db.LibrarySortFavoritedNewest:
		cursorFav := cursor.EffectiveFavoritedAt
		if cursorFav.IsZero() {
			cursorFav = time.Unix(0, 0).UTC()
		}
		fi := effectiveFavoritedAt(item)
		if !fi.Equal(cursorFav) {
			return fi.Before(cursorFav)
		}
		return item.ID.String() < cursor.ID.String()
	case db.LibrarySortLargest:
		if item.SizeBytes != cursor.SizeBytes {
			return item.SizeBytes < cursor.SizeBytes
		}
		return item.ID.String() < cursor.ID.String()
	case db.LibrarySortFilename:
		if item.OriginalFilename != cursor.OriginalFilename {
			return item.OriginalFilename > cursor.OriginalFilename
		}
		return item.ID.String() > cursor.ID.String()
	case db.LibrarySortShuffle:
		cursorKey := cursor.ShuffleKey
		if cursorKey == "" {
			cursorKey = db.ShuffleKey(seed, cursor.ID)
		}
		itemKey := db.ShuffleKey(seed, item.ID)
		if itemKey != cursorKey {
			return itemKey > cursorKey
		}
		return item.ID.String() > cursor.ID.String()
	default:
		if !item.CreatedAt.Equal(cursor.CreatedAt) {
			return item.CreatedAt.Before(cursor.CreatedAt)
		}
		return item.ID.String() < cursor.ID.String()
	}
}

func parseVectorLiteral(lit string) []float64 {
	trimmed := strings.TrimSpace(lit)
	trimmed = strings.TrimPrefix(trimmed, "[")
	trimmed = strings.TrimSuffix(trimmed, "]")
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return nil
		}
		out = append(out, v)
	}
	return out
}

func cosineSimilarity(a, b []float64) float64 {
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA <= 0 || normB <= 0 {
		return 0
	}
	sim := dot / (math.Sqrt(normA) * math.Sqrt(normB))
	if sim < 0 {
		return 0
	}
	if sim > 1 {
		return 1
	}
	return sim
}

func (m *MemoryImageRepo) SetImageFavorite(_ context.Context, id uuid.UUID, favorite bool) (*time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	img, ok := m.images[id]
	if !ok || img == nil || img.DeletedAt != nil {
		return nil, db.ErrNotFound
	}
	if favorite {
		if img.FavoritedAt == nil {
			now := time.Now().UTC()
			img.FavoritedAt = &now
		}
		cp := img.FavoritedAt.UTC()
		return &cp, nil
	}
	img.FavoritedAt = nil
	return nil, nil
}

func (m *MemoryImageRepo) BatchSetImageFavorite(_ context.Context, ids []uuid.UUID, favorite bool) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return 0, m.Err
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	var count int64
	now := time.Now().UTC()
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		img, ok := m.images[id]
		if !ok || img == nil || img.DeletedAt != nil {
			continue
		}
		if favorite {
			if img.FavoritedAt == nil {
				cp := now
				img.FavoritedAt = &cp
			}
		} else {
			img.FavoritedAt = nil
		}
		count++
	}
	return count, nil
}

func (m *MemoryImageRepo) CountFavoriteImages(ctx context.Context, safeMode bool) (int64, error) {
	page, err := m.ListLibraryImages(ctx, db.LibraryFilter{
		FavoritesOnly: true,
		SafeMode:      safeMode,
		Limit:         120,
	})
	if err != nil {
		return 0, err
	}
	// Walk pages if >120 in memory tests.
	total := int64(len(page.Items))
	cur := page.NextCursor
	for cur != nil {
		nextPage, err := m.ListLibraryImages(ctx, db.LibraryFilter{
			FavoritesOnly: true,
			SafeMode:      safeMode,
			Cursor:        cur,
			Limit:         120,
		})
		if err != nil {
			return 0, err
		}
		total += int64(len(nextPage.Items))
		cur = nextPage.NextCursor
	}
	return total, nil
}

func (m *MemoryImageRepo) BatchTrashImages(_ context.Context, ids []uuid.UUID, reason string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return 0, m.Err
	}
	if reason == "" {
		reason = db.DeletedReasonManual
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	now := time.Now().UTC()
	var count int64
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		img, ok := m.images[id]
		if !ok || img == nil || img.DeletedAt != nil {
			continue
		}
		ts := now
		rsn := reason
		img.DeletedAt = &ts
		img.DeletedReason = &rsn
		count++
	}
	return count, nil
}

func (m *MemoryImageRepo) BatchRestoreImagesWithReasons(_ context.Context, ids []uuid.UUID) ([]db.RestoredImageRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	records := make([]db.RestoredImageRecord, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		img, ok := m.images[id]
		if !ok || img == nil || img.DeletedAt == nil {
			continue
		}
		prevReason := ""
		if img.DeletedReason != nil {
			prevReason = *img.DeletedReason
		}
		img.DeletedAt = nil
		img.DeletedReason = nil
		if prevReason == db.DeletedReasonValidationReal || prevReason == db.DeletedReasonValidationNotPainting {
			img.ValidationOverride = true
		}
		records = append(records, db.RestoredImageRecord{
			ID:             id,
			PreviousReason: prevReason,
		})
	}
	return records, nil
}

func (m *MemoryImageRepo) BatchDeleteTrashedImages(_ context.Context, ids []uuid.UUID) (int64, []string, error) {
	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return 0, nil, err
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	var deletedIDs []uuid.UUID
	var paths []string
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		img, ok := m.images[id]
		if !ok || img == nil || img.DeletedAt == nil {
			continue
		}
		deletedIDs = append(deletedIDs, id)
		paths = append(paths, img.StoragePath)
		for _, v := range m.variants[id] {
			paths = append(paths, v.StoragePath)
		}
	}
	if len(deletedIDs) == 0 {
		m.mu.Unlock()
		return 0, nil, nil
	}
	idSet := make(map[uuid.UUID]struct{}, len(deletedIDs))
	for _, id := range deletedIDs {
		idSet[id] = struct{}{}
		delete(m.images, id)
		delete(m.variants, id)
	}
	filteredOrder := m.order[:0]
	for _, oid := range m.order {
		if _, removed := idSet[oid]; !removed {
			filteredOrder = append(filteredOrder, oid)
		}
	}
	m.order = filteredOrder
	tagRepo := m.tagRepo
	m.mu.Unlock()

	if tagRepo != nil {
		for _, id := range deletedIDs {
			tagRepo.deleteImageData(id)
		}
	}
	return int64(len(deletedIDs)), paths, nil
}

func (m *MemoryImageRepo) PreviewLibraryFilter(ctx context.Context, filter db.LibraryFilter, sampleLimit int) (*db.SavedSearchPreview, error) {
	if sampleLimit < 0 {
		sampleLimit = 0
	}
	if sampleLimit > 12 {
		sampleLimit = 12
	}
	f := filter
	f.Cursor = nil
	f.Limit = 120
	if f.Sort == db.LibrarySortShuffle && f.Seed == "" {
		f.Seed = "saved-search-preview"
	}
	page, err := m.ListLibraryImages(ctx, f)
	if err != nil {
		return nil, err
	}
	all := append([]db.LibraryImageItem(nil), page.Items...)
	cur := page.NextCursor
	for cur != nil {
		f.Cursor = cur
		nextPage, err := m.ListLibraryImages(ctx, f)
		if err != nil {
			return nil, err
		}
		all = append(all, nextPage.Items...)
		cur = nextPage.NextCursor
	}
	samples := make([]db.SavedSearchSampleImage, 0, min(sampleLimit, len(all)))
	for i := 0; i < len(all) && i < sampleLimit; i++ {
		samples = append(samples, db.SavedSearchSampleImage{
			ID:        all[i].ID,
			ThumbHash: all[i].ThumbHash,
			Rating:    all[i].Rating,
		})
	}
	return &db.SavedSearchPreview{
		MatchCount:   int64(len(all)),
		SampleImages: samples,
	}, nil
}
