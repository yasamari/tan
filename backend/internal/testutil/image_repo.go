package testutil

import (
	"context"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/yasamari/tan/backend/internal/db"
)

var _ db.ImageRepository = (*MemoryImageRepo)(nil)

// MemoryImageRepo is an in-memory thread-safe db.ImageRepository fake for tests.
type MemoryImageRepo struct {
	mu       sync.Mutex
	images   map[uuid.UUID]*db.Image
	order    []uuid.UUID
	variants map[uuid.UUID]map[string]db.ImageVariant
	Err      error
}

// NewMemoryImageRepo initializes an empty MemoryImageRepo.
func NewMemoryImageRepo() *MemoryImageRepo {
	return &MemoryImageRepo{
		images:   make(map[uuid.UUID]*db.Image),
		variants: make(map[uuid.UUID]map[string]db.ImageVariant),
	}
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

func (m *MemoryImageRepo) CreateImageWithTx(
	ctx context.Context,
	img *db.Image,
	afterInsert func(ctx context.Context, tx pgx.Tx) error,
) error {
	m.mu.Lock()
	err := m.Err
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if afterInsert != nil {
		if err := afterInsert(ctx, nil); err != nil {
			return err
		}
	}
	return m.CreateImage(ctx, img)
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

func (m *MemoryImageRepo) ListImageVariants(_ context.Context, imageID uuid.UUID) ([]db.ImageVariant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	byKind := m.variants[imageID]
	out := make([]db.ImageVariant, 0, len(byKind))
	for _, v := range byKind {
		out = append(out, v)
	}
	return out, nil
}

func (m *MemoryImageRepo) ListImageIDsMissingVariants(_ context.Context, requiredKinds []string, limit int) ([]uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []uuid.UUID
	for _, id := range m.order {
		byKind := m.variants[id]
		if len(byKind) < len(requiredKinds) {
			ids = append(ids, id)
		}
		if limit > 0 && len(ids) >= limit {
			break
		}
	}
	return ids, nil
}

func (m *MemoryImageRepo) ListAllImageIDs(_ context.Context, _ *uuid.UUID, limit int) ([]uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]uuid.UUID, 0, len(m.order))
	for _, id := range m.order {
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
