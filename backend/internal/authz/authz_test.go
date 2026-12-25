package authz

import (
	"testing"

	"github.com/dani-vaibhav/runwell/internal/store"
)

func TestPermissionMatrix(t *testing.T) {
	viewer := store.User{GlobalRole: store.RoleViewer}
	editor := store.User{GlobalRole: store.RoleEditor}
	admin := store.User{GlobalRole: store.RoleAdmin}
	readGrant := &store.Permission{Access: store.AccessViewer}
	writeGrant := &store.Permission{Access: store.AccessEditor}

	if CanRead(viewer, nil).Allowed {
		t.Fatal("viewer without grant must not read")
	}
	if !CanRead(viewer, readGrant).Allowed {
		t.Fatal("viewer with read grant must read")
	}
	if CanWrite(viewer, writeGrant).Allowed {
		t.Fatal("global viewer must stay read-only")
	}
	if CanWrite(editor, readGrant).Allowed {
		t.Fatal("editor with read grant must not write")
	}
	if !CanWrite(editor, writeGrant).Allowed {
		t.Fatal("editor with write grant must write")
	}
	if !CanRead(admin, nil).Allowed || !CanRead(admin, nil).Bypass {
		t.Fatal("admin must bypass missing grants for reads")
	}
	if !CanWrite(admin, nil).Allowed || !CanAdmin(admin) {
		t.Fatal("admin must write and administer")
	}
	if CanCreateCollection(viewer) {
		t.Fatal("viewer must not create collections")
	}
	if !CanCreateCollection(editor) || !CanCreateCollection(admin) {
		t.Fatal("editor and admin must create collections")
	}
}
