package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dani-vaibhav/runwell/internal/store"
)

const (
	BootstrapAdminEmail  = "admin@runwell.local"
	BootstrapEditorEmail = "editor@runwell.local"
	BootstrapViewerEmail = "viewer@runwell.local"

	CollectionSupportSlug = "support-runbooks"
	CollectionOnCallSlug  = "oncall-playbooks"
	CollectionSupportName = "Support Runbooks"
	CollectionOnCallName  = "On-call Playbooks"
)

// BootstrapUsers creates local development accounts when they are missing.
func BootstrapUsers(ctx context.Context, db store.Store, password string) error {
	if strings.TrimSpace(password) == "" {
		return fmt.Errorf("bootstrap password is required")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	accounts := []store.User{
		{Email: BootstrapAdminEmail, PasswordHash: hash, GlobalRole: store.RoleAdmin},
		{Email: BootstrapEditorEmail, PasswordHash: hash, GlobalRole: store.RoleEditor},
		{Email: BootstrapViewerEmail, PasswordHash: hash, GlobalRole: store.RoleViewer},
	}
	for _, account := range accounts {
		if _, err := db.GetUserByEmail(ctx, account.Email); err == nil {
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if _, err := db.CreateUser(ctx, account); err != nil {
			return err
		}
	}
	return nil
}

// BootstrapCollections seeds demo collections and grants for local development.
func BootstrapCollections(ctx context.Context, db store.Store) error {
	support, err := ensureCollection(ctx, db, CollectionSupportSlug, CollectionSupportName)
	if err != nil {
		return err
	}
	if _, err := ensureCollection(ctx, db, CollectionOnCallSlug, CollectionOnCallName); err != nil {
		return err
	}

	editor, err := db.GetUserByEmail(ctx, BootstrapEditorEmail)
	if err != nil {
		return err
	}
	viewer, err := db.GetUserByEmail(ctx, BootstrapViewerEmail)
	if err != nil {
		return err
	}
	if err := db.UpsertPermission(ctx, store.Permission{
		CollectionID: support.ID,
		UserID:       editor.ID,
		Access:       store.AccessEditor,
	}); err != nil {
		return err
	}
	return db.UpsertPermission(ctx, store.Permission{
		CollectionID: support.ID,
		UserID:       viewer.ID,
		Access:       store.AccessViewer,
	})
}

func ensureCollection(ctx context.Context, db store.Store, slug, name string) (store.Collection, error) {
	collections, err := db.ListCollections(ctx)
	if err != nil {
		return store.Collection{}, err
	}
	for _, collection := range collections {
		if collection.Slug == slug {
			return collection, nil
		}
	}
	return db.CreateCollection(ctx, store.Collection{Slug: slug, Name: name})
}
