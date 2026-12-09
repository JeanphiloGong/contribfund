package identityhttp

import (
	"encoding/json"
	"net/http"
	"time"
)

type currentUserResponse struct {
	User          userResponse           `json:"user"`
	WalletBinding *walletBindingResponse `json:"walletBinding"`
}

type userResponse struct {
	UserID      string  `json:"userId"`
	GiteaUserID string  `json:"giteaUserId"`
	GiteaLogin  string  `json:"giteaLogin"`
	DisplayName *string `json:"displayName"`
	AvatarURL   *string `json:"avatarUrl"`
}

type walletBindingResponse struct {
	ChainID       int64  `json:"chainId"`
	WalletAddress string `json:"walletAddress"`
	VerifiedAt    string `json:"verifiedAt"`
}

func (h *Handler) CurrentUser(w http.ResponseWriter, r *http.Request) {
	user, ok := AuthenticatedUserFromContext(r.Context())
	if !ok {
		writeAuthenticationRequired(w)
		return
	}

	response := currentUserResponse{
		User: userResponse{
			UserID:      user.ID,
			GiteaUserID: user.GiteaUserID,
			GiteaLogin:  user.GiteaLogin,
			DisplayName: user.DisplayName,
			AvatarURL:   user.AvatarURL,
		},
	}
	if binding := user.ActiveWalletBinding; binding != nil {
		response.WalletBinding = &walletBindingResponse{
			ChainID:       binding.ChainID,
			WalletAddress: binding.WalletAddress,
			VerifiedAt:    binding.VerifiedAt.UTC().Format(time.RFC3339),
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}
