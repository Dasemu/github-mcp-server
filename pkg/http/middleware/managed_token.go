package middleware

import (
	"log/slog"
	"net/http"

	ghcontext "github.com/github/github-mcp-server/v2/pkg/context"
	"github.com/github/github-mcp-server/v2/pkg/managedtoken"
	"github.com/github/github-mcp-server/v2/pkg/utils"
)

// WithManagedToken swaps the gateway's token for the stored replacement. It must
// run after ExtractUserToken. It does nothing when the feature is off.
func WithManagedToken(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			store := managedtoken.FromEnv()
			info, ok := ghcontext.GetTokenInfo(r.Context())
			if store == nil || !ok || !store.Matches(info.Token) {
				next.ServeHTTP(w, r)
				return
			}

			ctx := managedtoken.WithGateway(r.Context())
			token, found, err := store.Load()
			if err != nil {
				logger.Error("managed token", "error", err)
			}
			if found {
				probe := &http.Request{Header: http.Header{"Authorization": {"Bearer " + token}}}
				if tokenType, parsed, err := utils.ParseAuthorizationHeader(probe); err == nil {
					ctx = ghcontext.WithTokenInfo(ctx, &ghcontext.TokenInfo{Token: parsed, TokenType: tokenType})
				}
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
