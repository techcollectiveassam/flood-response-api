package auth

type LoginRequest struct {
	Email    string `json:"email" binding:"omitempty,email,max=255"`
	Mobile   string `json:"mobile" binding:"omitempty,max=20"`
	Password string `json:"password" binding:"required,max=1024"`
}

type LoginResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}
