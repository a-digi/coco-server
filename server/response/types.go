package response

// ErrorBody is the standard API error envelope. Referenced by swag @Failure annotations.
type ErrorBody struct {
	Error   bool   `json:"error"   example:"true"`
	Message string `json:"message" example:"resource not found"`
}
