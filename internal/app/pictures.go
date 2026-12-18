package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/file"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/user"
)

// avatarPurpose is the purpose recorded on the files that are the pictures of users.
const avatarPurpose = "avatar"

// pictures adapts the file module to user.Pictures: a picture is a file of the tenant with the purpose avatar.
type pictures struct{ files *file.Service }

func (p pictures) Store(ctx context.Context, name, uploadedBy string, content io.Reader) (string, error) {
	f, err := p.files.Upload(ctx, file.UploadInput{Name: name, Purpose: avatarPurpose, UploadedBy: uploadedBy, Content: content})
	if errors.Is(err, file.ErrEmpty) || errors.Is(err, file.ErrTypeNotAllowed) {
		return "", user.ErrNotImage
	}
	if err != nil {
		return "", fmt.Errorf("store picture: %w", err)
	}
	// The file module also accepts a PDF; a picture must be an image.
	if !strings.HasPrefix(f.ContentType, "image/") {
		if err := p.files.Delete(ctx, f.ID); err != nil && !errors.Is(err, core.ErrNotFound) {
			return "", fmt.Errorf("remove rejected picture: %w", err)
		}
		return "", user.ErrNotImage
	}
	return f.ID, nil
}

func (p pictures) Open(ctx context.Context, id string) (string, int64, io.ReadCloser, error) {
	f, rc, err := p.files.Open(ctx, id)
	if err != nil {
		return "", 0, nil, err
	}
	return f.ContentType, f.Size, rc, nil
}

func (p pictures) Remove(ctx context.Context, id string) error {
	if err := p.files.Delete(ctx, id); err != nil && !errors.Is(err, core.ErrNotFound) {
		return fmt.Errorf("remove picture: %w", err)
	}
	return nil
}
