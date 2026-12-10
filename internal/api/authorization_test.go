package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/stellwerk-labs/golib/hecho"
	"github.com/stellwerk-labs/golib/herrors"
	iamapi "github.com/stellwerk-labs/platform-orchestrator-iam/shared/genclient"
	"github.com/stellwerk-labs/platform-orchestrator-iam/shared/userid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/api/middleware"
)

func TestAuthorizationIsDecidedByIAMWhenTheOrganizationHeaderIsSent(t *testing.T) {
	caller := userid.NewHumanUserId()
	iamClient, iamCalls := denyingIAM(t, caller)
	s := &Server{Logger: zap.NewNop(), IamClient: iamClient}
	request := httptest.NewRequest(http.MethodGet, "/orgs/acme/projects", nil)
	request.Header.Set("Po-Org-Id", "acme")

	err := middleware.EchoCtxMiddleware(func(c echo.Context) error {
		return s.innerCheck(c.Request().Context(), caller, "acme", []iamapi.ResourcePermissionCheck{orgCheck("acme", PermissionProjectRead)})
	})(echo.New().NewContext(request, httptest.NewRecorder()))

	var refusal *herrors.PlatformOrchestratorError
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, http.StatusForbidden, refusal.StatusCode)
	require.Equal(t, int32(1), iamCalls.Load(), "IAM decides")
}

// The server has no database: the refusal must come before any state is read,
// so a regression that reaches storage fails with a nil dereference.
func TestProjectRoutesRefuseCallersIAMDeniesWhenTheOrganizationHeaderIsSent(t *testing.T) {
	caller := userid.NewHumanUserId()
	iamClient, iamCalls := denyingIAM(t, caller)
	e, err := hecho.DefaultEchoServerWithValidation(&hecho.ValidatedServerConfig{AppName: "authorization-test", Logger: zap.NewNop(), OpenAPIRawSchema: MustDecodeOpenApiSpec()})
	require.NoError(t, err)
	e.Use(middleware.EchoCtxMiddleware)
	(&Server{Logger: zap.NewNop(), IamClient: iamClient}).MapRoutes(e)

	for name, route := range map[string]struct{ method, body string }{
		"list":   {http.MethodGet, ""},
		"create": {http.MethodPost, `{"id":"sample-project"}`},
	} {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(route.method, "/orgs/acme/projects", strings.NewReader(route.body))
			if route.body != "" {
				request.Header.Set("Content-Type", "application/json")
			}
			request.Header.Set("From", caller.String())
			request.Header.Set("Po-Org-Id", "acme")
			response := httptest.NewRecorder()
			e.ServeHTTP(response, request)
			require.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
			require.NotZero(t, iamCalls.Swap(0), "IAM decides")
		})
	}
}

// denyingIAM refuses every check for caller and counts the checks it was asked.
func denyingIAM(t *testing.T, caller uuid.UUID) (*iamapi.ClientWithResponses, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	iam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body iamapi.InternalAuthorizeBody
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, caller, body.UserId)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"HTTP-403","message":"denied","details":{}}`))
	}))
	t.Cleanup(iam.Close)
	client, err := iamapi.NewClientWithResponses(iam.URL)
	require.NoError(t, err)
	return client, &calls
}
