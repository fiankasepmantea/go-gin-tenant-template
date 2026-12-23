package user

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
)

// ErrNotImage: the file sent as the picture of a user is not an image.
var ErrNotImage = errors.New("user: the picture is not an image")

// ErrNoPictures: the application was built without a place to keep pictures (WithPictures was not called).
var ErrNoPictures = errors.New("user: pictures are not available")

// Pictures keeps the pictures of the users. The application adapts the file module to it, so this package does
// not depend on the file module. A picture is a file of the same tenant.
type Pictures interface {
	// Store saves an image of the tenant and returns its file id (ErrNotImage when the content is not an image).
	Store(ctx context.Context, name, uploadedBy string, content io.Reader) (string, error)
	// Open returns the content type, the size and the content of a picture; core.ErrNotFound when it is gone.
	// The caller closes the content.
	Open(ctx context.Context, id string) (contentType string, size int64, content io.ReadCloser, err error)
	// Remove deletes a picture. A picture that is gone already is not an error.
	Remove(ctx context.Context, id string) error
}

// WithPictures turns on the pictures of users (avatars) and returns the service.
func (s *Service) WithPictures(p Pictures) *Service {
	s.pictures = p
	return s
}

// requireSees is requireVisible for reading: the viewer must see the user, nothing more.
func (s *Service) requireSees(ctx context.Context, v Viewer, id string) error {
	if !v.Limited || v.UserID == id {
		return nil
	}
	u, err := s.store.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if !v.sees(u) {
		return core.ErrNotFound
	}
	return nil
}

// Profile returns the user actorID: the data behind "who am I" (name, group, level, unit, picture).
func (s *Service) Profile(ctx context.Context, actorID string) (*User, error) {
	return s.store.GetByID(ctx, actorID)
}

// SetPictureAs stores content as the picture of the user id. The viewer must be able to change that user (same
// rules as Update). The old picture is removed.
func (s *Service) SetPictureAs(ctx context.Context, actorID, id, name string, content io.Reader) (*User, error) {
	if s.pictures == nil {
		return nil, ErrNoPictures
	}
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if err := s.requireVisible(ctx, v, id); err != nil {
		return nil, err
	}
	target, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	fileID, err := s.pictures.Store(ctx, name, actorID, content)
	if err != nil {
		return nil, err
	}
	if err := s.store.Update(ctx, id, map[string]any{"avatar_file_id": fileID}); err != nil {
		_ = s.pictures.Remove(ctx, fileID) // do not leave a picture nobody points to
		return nil, err
	}
	if target.AvatarFileID != nil {
		_ = s.pictures.Remove(ctx, *target.AvatarFileID) // an orphan is only wasted space; the new picture is set
	}
	return s.store.GetByID(ctx, id)
}

// RemovePictureAs removes the picture of the user id. The viewer must be able to change that user.
func (s *Service) RemovePictureAs(ctx context.Context, actorID, id string) (*User, error) {
	if s.pictures == nil {
		return nil, ErrNoPictures
	}
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if err := s.requireVisible(ctx, v, id); err != nil {
		return nil, err
	}
	target, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if target.AvatarFileID == nil {
		return target, nil
	}
	if err := s.store.Update(ctx, id, map[string]any{"avatar_file_id": nil}); err != nil {
		return nil, err
	}
	_ = s.pictures.Remove(ctx, *target.AvatarFileID)
	return s.store.GetByID(ctx, id)
}

// Picture is an opened picture of a user.
type Picture struct {
	ContentType string
	Size        int64
	Content     io.ReadCloser
}

// OpenPictureAs opens the picture of the user id for the user actorID, who must see that user. core.ErrNotFound
// when the user has no picture (or the file is gone).
func (s *Service) OpenPictureAs(ctx context.Context, actorID, id string) (*Picture, error) {
	if s.pictures == nil {
		return nil, ErrNoPictures
	}
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if err := s.requireSees(ctx, v, id); err != nil {
		return nil, err
	}
	target, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if target.AvatarFileID == nil {
		return nil, core.ErrNotFound
	}
	ctype, size, rc, err := s.pictures.Open(ctx, *target.AvatarFileID)
	if err != nil {
		return nil, fmt.Errorf("users: open picture: %w", err)
	}
	return &Picture{ContentType: ctype, Size: size, Content: rc}, nil
}

// TransfersAs lists the moves of the user id between units and groups, newest first, for a viewer who sees that user.
func (s *Service) TransfersAs(ctx context.Context, actorID, id string) ([]Transfer, error) {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if err := s.requireVisible(ctx, v, id); err != nil {
		return nil, err
	}
	if _, err := s.store.GetByID(ctx, id); err != nil {
		return nil, err // an unknown user is a 404
	}
	return s.store.ListTransfers(ctx, id)
}
