package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PostRepository manages normalized external authors, source posts, image-post links, and ordered pages.
type PostRepository interface {
	UpsertAuthor(ctx context.Context, author *Author, preferredArtistTag string) (*Author, error)
	UpsertPost(ctx context.Context, post *Post) (*Post, error)
	LinkImagePost(ctx context.Context, link *ImagePostLink) error
	GetPostByID(ctx context.Context, id uuid.UUID) (*Post, error)
	ListImagePosts(ctx context.Context, imageID uuid.UUID) ([]ImagePostDetail, error)
	ListImagePostsByImageIDs(ctx context.Context, imageIDs []uuid.UUID) (map[uuid.UUID][]ImagePostDetail, error)
	ListPostPages(ctx context.Context, postID uuid.UUID) ([]PostPageSummary, error)
}

// BunPostRepository implements PostRepository using Bun on PostgreSQL.
type BunPostRepository struct {
	db *bun.DB
}

var _ PostRepository = (*BunPostRepository)(nil)

// NewPostRepository constructs a BunPostRepository.
func NewPostRepository(db *bun.DB) *BunPostRepository {
	return &BunPostRepository{db: db}
}

func (r *BunPostRepository) conn(ctx context.Context) bun.IDB {
	return connFromContext(ctx, r.db)
}

// UpsertAuthor inserts or updates an external author keyed by (site, external_id),
// preserving any already-linked canonical artist tag_id so handle changes do not split tags.
func (r *BunPostRepository) UpsertAuthor(ctx context.Context, author *Author, preferredArtistTag string) (*Author, error) {
	if author == nil {
		return nil, errors.New("author must not be nil")
	}
	author.Site = strings.ToLower(strings.TrimSpace(author.Site))
	author.ExternalID = strings.TrimSpace(author.ExternalID)
	if author.Site == "" || author.ExternalID == "" {
		return nil, errors.New("author site and external_id are required")
	}

	now := time.Now().UTC()
	if author.ID == uuid.Nil {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("generate author id: %w", err)
		}
		author.ID = id
	}
	if author.CreatedAt.IsZero() {
		author.CreatedAt = now
	}
	author.UpdatedAt = now

	conn := r.conn(ctx)
	var stored Author
	err := conn.NewInsert().
		Model(author).
		On("CONFLICT (site, external_id) DO UPDATE").
		Set("name = COALESCE(EXCLUDED.name, a.name)").
		Set("handle = COALESCE(EXCLUDED.handle, a.handle)").
		Set("url = COALESCE(EXCLUDED.url, a.url)").
		Set("tag_id = COALESCE(a.tag_id, EXCLUDED.tag_id)").
		Set("updated_at = EXCLUDED.updated_at").
		Returning("*").
		Scan(ctx, &stored)
	if err != nil {
		return nil, fmt.Errorf("upsert author: %w", err)
	}

	normTag := NormalizeTagName(preferredArtistTag)
	if stored.TagID == nil && normTag != "" {
		tagModel := &Tag{
			Name:      normTag,
			Category:  TagCategoryArtist,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if _, err := conn.NewInsert().
			Model(tagModel).
			On("CONFLICT (name) DO NOTHING").
			Exec(ctx); err != nil {
			return nil, fmt.Errorf("ensure artist tag %q: %w", normTag, err)
		}

		var tagID int64
		if err := conn.NewSelect().
			Model((*Tag)(nil)).
			Column("id").
			Where("name = ?", normTag).
			Limit(1).
			Scan(ctx, &tagID); err != nil {
			return nil, fmt.Errorf("resolve artist tag %q: %w", normTag, err)
		}

		var linkedTagID *int64
		err := conn.NewUpdate().
			Model((*Author)(nil)).
			Set("tag_id = COALESCE(tag_id, ?)", tagID).
			Set("updated_at = ?", now).
			Where("id = ?", stored.ID).
			Returning("tag_id").
			Scan(ctx, &linkedTagID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("link artist tag to author: %w", err)
		}
		if linkedTagID != nil {
			stored.TagID = linkedTagID
		} else {
			stored.TagID = &tagID
		}
	}

	return &stored, nil
}

// UpsertPost inserts a post or updates metadata on (site, external_id) conflict,
// returning the persisted row including its canonical ID.
func (r *BunPostRepository) UpsertPost(ctx context.Context, post *Post) (*Post, error) {
	post.Site = strings.ToLower(strings.TrimSpace(post.Site))
	now := time.Now().UTC()
	if post.CreatedAt.IsZero() {
		post.CreatedAt = now
	}
	post.UpdatedAt = now
	if len(post.RawMetadata) == 0 {
		post.RawMetadata = json.RawMessage("{}")
	}

	var stored Post
	err := r.conn(ctx).NewInsert().
		Model(post).
		On("CONFLICT (site, external_id) DO UPDATE").
		Set("source_url = EXCLUDED.source_url").
		Set("title = COALESCE(EXCLUDED.title, p.title)").
		Set("caption = COALESCE(EXCLUDED.caption, p.caption)").
		Set("author_id = COALESCE(EXCLUDED.author_id, p.author_id)").
		Set("posted_at = COALESCE(EXCLUDED.posted_at, p.posted_at)").
		Set("raw_metadata = CASE WHEN EXCLUDED.raw_metadata <> '{}'::jsonb THEN EXCLUDED.raw_metadata ELSE p.raw_metadata END").
		Set("updated_at = EXCLUDED.updated_at").
		Returning("*").
		Scan(ctx, &stored)
	if err != nil {
		return nil, fmt.Errorf("upsert post: %w", err)
	}
	return &stored, nil
}

// LinkImagePost associates image_id with post_id at page_index (idempotent on existing links)
// and synchronizes images.posted_at to the earliest linked post publication timestamp.
func (r *BunPostRepository) LinkImagePost(ctx context.Context, link *ImagePostLink) error {
	if link == nil || link.ImageID == uuid.Nil || link.PostID == uuid.Nil {
		return errors.New("image_id and post_id are required")
	}
	if link.PageIndex < 0 {
		link.PageIndex = 0
	}
	if link.CreatedAt.IsZero() {
		link.CreatedAt = time.Now().UTC()
	}
	conn := r.conn(ctx)
	if _, err := conn.NewInsert().
		Model(link).
		On("CONFLICT DO NOTHING").
		Exec(ctx); err != nil {
		return fmt.Errorf("link image post: %w", err)
	}
	if _, err := conn.NewRaw(`
		UPDATE images AS i
		SET posted_at = CASE
			WHEN i.posted_at IS NULL THEN p.posted_at
			ELSE LEAST(i.posted_at, p.posted_at)
		END
		FROM posts AS p
		WHERE i.id = ? AND p.id = ? AND p.posted_at IS NOT NULL
	`, link.ImageID, link.PostID).Exec(ctx); err != nil {
		return fmt.Errorf("sync image posted_at: %w", err)
	}
	return nil
}

func (r *BunPostRepository) GetPostByID(ctx context.Context, id uuid.UUID) (*Post, error) {
	return scanOne[Post](ctx, r.conn(ctx).NewSelect().
		Model((*Post)(nil)).
		Relation("Author").
		Where("p.id = ?", id).
		Limit(1))
}

// ListImagePosts returns all source posts linked to imageID along with their authors and sibling pages.
func (r *BunPostRepository) ListImagePosts(ctx context.Context, imageID uuid.UUID) ([]ImagePostDetail, error) {
	byImage, err := r.ListImagePostsByImageIDs(ctx, []uuid.UUID{imageID})
	if err != nil {
		return nil, err
	}
	if posts := byImage[imageID]; posts != nil {
		return posts, nil
	}
	return []ImagePostDetail{}, nil
}

// ListImagePostsByImageIDs batch-loads all source posts, authors, and ordered active sibling pages for imageIDs.
func (r *BunPostRepository) ListImagePostsByImageIDs(ctx context.Context, imageIDs []uuid.UUID) (map[uuid.UUID][]ImagePostDetail, error) {
	result := make(map[uuid.UUID][]ImagePostDetail, len(imageIDs))
	if len(imageIDs) == 0 {
		return result, nil
	}

	var links []ImagePostLink
	if err := r.conn(ctx).NewSelect().
		Model(&links).
		Where("ip.image_id IN (?)", bun.In(imageIDs)).
		OrderExpr("ip.image_id ASC, ip.created_at ASC, ip.post_id ASC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list image post links: %w", err)
	}
	if len(links) == 0 {
		return result, nil
	}

	postIDs := make([]uuid.UUID, 0, len(links))
	seenPostIDs := make(map[uuid.UUID]struct{}, len(links))
	for _, l := range links {
		if _, ok := seenPostIDs[l.PostID]; !ok {
			seenPostIDs[l.PostID] = struct{}{}
			postIDs = append(postIDs, l.PostID)
		}
	}

	var posts []Post
	if err := r.conn(ctx).NewSelect().
		Model(&posts).
		Relation("Author").
		Where("p.id IN (?)", bun.In(postIDs)).
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("load linked posts: %w", err)
	}
	postByID := make(map[uuid.UUID]Post, len(posts))
	for _, p := range posts {
		postByID[p.ID] = p
	}

	pagesByPost, err := r.listPostPagesByPostIDs(ctx, postIDs)
	if err != nil {
		return nil, err
	}

	for _, l := range links {
		p, ok := postByID[l.PostID]
		if !ok {
			continue
		}
		pages := pagesByPost[p.ID]
		if pages == nil {
			pages = []PostPageSummary{}
		}
		result[l.ImageID] = append(result[l.ImageID], ImagePostDetail{
			Post:           p,
			PageIndex:      l.PageIndex,
			SourceMediaURL: l.SourceMediaURL,
			Pages:          pages,
		})
	}
	return result, nil
}

func (r *BunPostRepository) listPostPagesByPostIDs(ctx context.Context, postIDs []uuid.UUID) (map[uuid.UUID][]PostPageSummary, error) {
	result := make(map[uuid.UUID][]PostPageSummary, len(postIDs))
	if len(postIDs) == 0 {
		return result, nil
	}

	var rows []struct {
		PostID      uuid.UUID  `bun:"post_id"`
		ID          uuid.UUID  `bun:"id"`
		PageIndex   int        `bun:"page_index"`
		ThumbHash   *string    `bun:"thumbhash"`
		Width       *int       `bun:"width"`
		Height      *int       `bun:"height"`
		FavoritedAt *time.Time `bun:"favorited_at"`
	}
	if err := r.conn(ctx).NewSelect().
		TableExpr("image_posts AS ip").
		ColumnExpr("ip.post_id").
		ColumnExpr("i.id").
		ColumnExpr("ip.page_index").
		ColumnExpr("i.thumbhash").
		ColumnExpr("i.width").
		ColumnExpr("i.height").
		ColumnExpr("i.favorited_at").
		Join("JOIN images AS i ON i.id = ip.image_id").
		Where("ip.post_id IN (?) AND i.deleted_at IS NULL", bun.In(postIDs)).
		OrderExpr("ip.post_id ASC, ip.page_index ASC, i.id ASC").
		Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("list post pages by post ids: %w", err)
	}
	for _, row := range rows {
		result[row.PostID] = append(result[row.PostID], PostPageSummary{
			ID:          row.ID,
			PageIndex:   row.PageIndex,
			ThumbHash:   row.ThumbHash,
			Width:       row.Width,
			Height:      row.Height,
			FavoritedAt: row.FavoritedAt,
		})
	}
	return result, nil
}

func (r *BunPostRepository) ListPostPages(ctx context.Context, postID uuid.UUID) ([]PostPageSummary, error) {
	byPost, err := r.listPostPagesByPostIDs(ctx, []uuid.UUID{postID})
	if err != nil {
		return nil, err
	}
	if pages := byPost[postID]; pages != nil {
		return pages, nil
	}
	return []PostPageSummary{}, nil
}
