package modelrouteradmin

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/routing/routeadvice"
	"tokevo/core/internal/responses"
)

// SuggestionDTO is one change that past evaluations or traffic support. Nothing
// is changed until an administrator saves the policy.
type SuggestionDTO struct {
	ID      string           `json:"id" example:"strength:fast:coding:openai/gpt-5.4-mini"`
	Kind    routeadvice.Kind `json:"kind" enums:"strength,try_cheaper,start_canary,back_to_shadow,reorder"`
	Summary string           `json:"summary" example:"In tier fast, let openai/gpt-5.4-mini go first for work of the kind coding"`
	// Evidence says in words what was counted.
	Evidence []string `json:"evidence"`
	// Caution is what the evidence does not show.
	Caution string `json:"caution,omitempty"`
	// Policy is the current policy with this one change, ready to review and save.
	Policy PolicyResponse `json:"policy"`
}

// SuggestionsResponse is what the evidence says about one policy now.
type SuggestionsResponse struct {
	PolicyVersion int `json:"policy_version"`
	// Since is where the traffic starts: the policy's last change, at most 28 days ago.
	Since time.Time `json:"since"`
	// Requests are the routed requests read, and Evaluations the saved test-set runs.
	Requests    int64           `json:"requests"`
	Evaluations int             `json:"evaluations"`
	Data        []SuggestionDTO `json:"data"`
}

// Suggestions
// @Summary Suggest changes to a routing policy
// @Description Reads saved evaluations and the routed traffic since the policy last changed, and answers the changes they support, each with its evidence and the policy as it would be. It changes nothing: to accept one, review its policy and save it.
// @Tags Admin Model API
// @Security BearerAuth
// @Produce json
// @Param organization_id query int false "The organization whose own policy to look at; without it, the platform policy"
// @Success 200 {object} modelrouteradmin.SuggestionsResponse "Suggestions, possibly none"
// @Failure 404 {object} responses.ErrorResponse "No such policy"
// @Router /v1/admin/models/router/suggestions [get]
func (h *Handler) Suggestions(c *gin.Context) {
	var orgID *uint
	if raw := c.Query("organization_id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "organization_id must be a positive integer", "8f3d2b61-4a7e-4c19-9b05-6e1a0c7d3f08")
			return
		}
		given := uint(id)
		orgID = &given
	}
	advice, err := h.adviser.Advise(c.Request.Context(), orgID)
	if err != nil {
		responses.HandleError(c, err, "Failed to look for suggestions")
		return
	}
	if advice == nil {
		responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, "there is no such routing policy", "8f3d2b61-4a7e-4c19-9b05-6e1a0c7d3f09")
		return
	}
	out := SuggestionsResponse{PolicyVersion: advice.Policy.Version, Since: advice.Since, Requests: advice.Requests,
		Evaluations: advice.Evaluations, Data: []SuggestionDTO{}}
	for _, s := range advice.Suggestions {
		out.Data = append(out.Data, SuggestionDTO{ID: s.ID, Kind: s.Kind, Summary: s.Summary, Evidence: s.Evidence, Caution: s.Caution, Policy: toResponse(s.Policy)})
	}
	c.JSON(http.StatusOK, out)
}
