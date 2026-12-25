package authz

import "github.com/dani-vaibhav/runwell/internal/store"

// Decision is the result of a collection authorization check.
type Decision struct {
	Allowed bool
	Bypass  bool
}

// CanRead reports whether the user may read a collection.
func CanRead(user store.User, grant *store.Permission) Decision {
	if user.GlobalRole == store.RoleAdmin {
		return Decision{Allowed: true, Bypass: grant == nil}
	}
	if grant == nil {
		return Decision{}
	}
	return Decision{Allowed: grant.Access == store.AccessViewer || grant.Access == store.AccessEditor}
}

// CanWrite reports whether the user may change collection documents.
func CanWrite(user store.User, grant *store.Permission) Decision {
	if user.GlobalRole == store.RoleAdmin {
		return Decision{Allowed: true, Bypass: grant == nil || grant.Access != store.AccessEditor}
	}
	if user.GlobalRole != store.RoleEditor || grant == nil {
		return Decision{}
	}
	return Decision{Allowed: grant.Access == store.AccessEditor}
}

// CanAdmin reports whether the user may perform global administration.
func CanAdmin(user store.User) bool {
	return user.GlobalRole == store.RoleAdmin
}

// CanCreateCollection reports whether the user may create a collection.
func CanCreateCollection(user store.User) bool {
	return user.GlobalRole == store.RoleAdmin || user.GlobalRole == store.RoleEditor
}
