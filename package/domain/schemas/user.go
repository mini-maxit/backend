package schemas

import (
	"time"

	"github.com/mini-maxit/backend/package/domain/types"
)

// User represents the user.
type User struct {
	ID        int64          `json:"id"`
	Name      string         `json:"name"`
	Surname   string         `json:"surname"`
	Email     string         `json:"email"`
	Role      types.UserRole `json:"role,omitempty"`
	CreatedAt time.Time      `json:"createdAt,omitzero"`
}

// WithoutAdminFields drops what only admins and the user themself may see.
func (u User) WithoutAdminFields() User {
	u.Role = ""
	u.CreatedAt = time.Time{}
	return u
}

// Struct to embed basic user info
type UserInfo struct {
	ID      int64  `json:"id,omitempty"` // left out where students can see someone else
	Name    string `json:"name"`
	Surname string `json:"surname"`
}

// UserCreate represents the user create request.
type UserEdit struct {
	Name    *string         `json:"name,omitempty"`
	Surname *string         `json:"surname,omitempty"`
	Email   *string         `json:"email,omitempty"`
	Role    *types.UserRole `json:"role,omitempty"`
}

// UserIDs represents the user IDs request.
type UserIDs struct {
	UserIDs []int64 `json:"userIDs"`
}

// UserChangePassword represents the user change password request.
type UserChangePassword struct {
	OldPassword        string `json:"oldPassword"`
	NewPassword        string `json:"newPassword" validate:"required,password,gte=8,lte=50"`
	NewPasswordConfirm string `json:"newPasswordConfirm" validate:"required,eqfield=NewPassword,gte=8,lte=50"`
}

// UserResetPasswordResponse holds the generated password, shown to the admin only once.
type UserResetPasswordResponse struct {
	NewPassword string `json:"newPassword"`
}
