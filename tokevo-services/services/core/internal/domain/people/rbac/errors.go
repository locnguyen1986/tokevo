package rbac

import "errors"

var ErrSystemRoleProtected = errors.New("rbac: system role is protected")

var ErrOwnerFloorViolation = errors.New("rbac: owner floor violation")

var ErrNotFound = errors.New("rbac: not found")
