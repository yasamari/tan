package testutil

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"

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
	usernames map[uuid.UUID]string
	tagRepo   *MemoryTagRepo
	Err       error
}

// NewMemoryImageRepo initializes an empty MemoryImageRepo.
func NewMemoryImageRepo() *MemoryImageRepo {
	return &MemoryImageRepo{
		images:    make(map[uuid.UUID]*db.Image),
		variants:  make(map[uuid.UUID]map[string]db.ImageVariant),
		usernames: make(map[uuid.UUID]string),
	}
}

// AttachTagRepo links a MemoryTagRepo so tag/embedding queries work across both fakes.
func (m *MemoryImageRepo) AttachTagRepo(tagRepo *MemoryTagRepo) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tagRepo = tagRepo
}

// SetUsername registers a username for a user ID so GetImageDetail can return uploaded_by.
func (m *MemoryImageRepo) SetUsername(userID uuid.UUID, username string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.usernames[userID] = username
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
	for id := range m.images {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return ids[i].String() < ids[j].String()
	})
	return ids
}

func (m *MemoryImageRepo) ListImageIDsMissingVariants(_ context.Context, requiredKinds []string, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if len(requiredKinds) == 0 {
		return nil, nil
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
				if _, ok := byKind[k]; !ok {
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

		matched = append(matched, buildLibraryItem(img, variantsCopy[img.ID], tags))
	}

	sortLibraryItems(matched, sortMode)
	totalCount := int64(len(matched))

	if filter.Cursor != nil && filter.Cursor.ID != uuid.Nil {
		filtered := matched[:0]
		for _, item := range matched {
			if matchesLibraryCursor(item, sortMode, filter.Cursor) {
				filtered = append(filtered, item)
			}
		}
		matched = filtered
	}

	var nextCursor *db.LibraryCursor
	if len(matched) > limit {
		matched = matched[:limit]
		last := matched[len(matched)-1]
		nextCursor = &db.LibraryCursor{
			ID:               last.ID,
			CreatedAt:        last.CreatedAt.UTC(),
			SizeBytes:        last.SizeBytes,
			OriginalFilename: last.OriginalFilename,
		}
	}
	if matched == nil {
		matched = []db.LibraryImageItem{}
	}

	return &db.LibraryPage{
		Items:      matched,
		NextCursor: nextCursor,
		TotalCount: totalCount,
	}, nil
}

func (m *MemoryImageRepo) GetImageDetail(_ context.Context, id uuid.UUID) (*db.ImageDetailRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	img, ok := m.images[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	var uploader *string
	if name, ok := m.usernames[img.UserID]; ok && name != "" {
		cpName := name
		uploader = &cpName
	}
	return &db.ImageDetailRecord{
		Image:            *img,
		UploaderUsername: uploader,
		Variants:         m.listImageVariantsLocked(id),
	}, nil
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

func (m *MemoryImageRepo) ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int) ([]db.SimilarImageItem, bool, error) {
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
	if _, ok := m.images[imageID]; !ok {
		m.mu.Unlock()
		return nil, false, db.ErrNotFound
	}
	tagRepo := m.tagRepo
	imgs := make(map[uuid.UUID]*db.Image, len(m.images))
	for id, img := range m.images {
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
		sim := cosineSimilarity(targetVec, otherVec)
		results = append(results, db.SimilarImageItem{
			LibraryImageItem: buildLibraryItem(img, variantsCopy[otherID], tags),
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
	item := db.LibraryImageItem{
		ID:               img.ID,
		UserID:           img.UserID,
		OriginalFilename: img.OriginalFilename,
		MimeType:         img.MimeType,
		SizeBytes:        img.SizeBytes,
		Width:            img.Width,
		Height:           img.Height,
		ThumbHash:        thumbHash,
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

func sortLibraryItems(items []db.LibraryImageItem, sortMode string) {
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch sortMode {
		case db.LibrarySortOldest:
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.Before(b.CreatedAt)
			}
			return a.ID.String() < b.ID.String()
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
		default:
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.After(b.CreatedAt)
			}
			return a.ID.String() > b.ID.String()
		}
	})
}

func matchesLibraryCursor(item db.LibraryImageItem, sortMode string, cursor *db.LibraryCursor) bool {
	switch sortMode {
	case db.LibrarySortOldest:
		if !item.CreatedAt.Equal(cursor.CreatedAt) {
			return item.CreatedAt.After(cursor.CreatedAt)
		}
		return item.ID.String() > cursor.ID.String()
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
