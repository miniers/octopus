package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/server/middleware"
	"github.com/bestruirui/octopus/internal/server/resp"
	"github.com/bestruirui/octopus/internal/server/router"
	"github.com/dlclark/regexp2"
	"github.com/gin-gonic/gin"
)

func validateGroupName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil
	}
	if strings.ContainsAny(trimmed, " :：\t\n\r") {
		return fmt.Errorf("group name cannot contain spaces or colon(:/：)")
	}
	return nil
}

func respondGroupTestError(c *gin.Context, err error) {
	if errors.Is(err, op.ErrGroupNotFound) || errors.Is(err, op.ErrGroupItemNotFound) {
		resp.Error(c, http.StatusNotFound, resp.ErrResourceNotFound)
		return
	}
	resp.Error(c, http.StatusInternalServerError, err.Error())
	return
}

func init() {
	router.NewGroupRouter("/api/v1/group").
		Use(middleware.Auth()).
		Use(middleware.RequireJSON()).
		AddRoute(
			router.NewRoute("/list", http.MethodGet).
				Handle(getGroupList),
		).
		AddRoute(
			router.NewRoute("/create", http.MethodPost).
				Handle(createGroup),
		).
		AddRoute(
			router.NewRoute("/update", http.MethodPost).
				Handle(updateGroup),
		).
		AddRoute(
			router.NewRoute("/delete/:id", http.MethodDelete).
				Handle(deleteGroup),
		).
		AddRoute(
			router.NewRoute("/test/:id", http.MethodPost).
				Handle(testGroup),
		).
		AddRoute(
			router.NewRoute("/test-item/:itemID", http.MethodPost).
				Handle(testGroupItem),
		)
}

func getGroupList(c *gin.Context) {
	groups, err := op.GroupList(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, groups)
}

func createGroup(c *gin.Context) {
	var group model.Group
	if err := c.ShouldBindJSON(&group); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateGroupName(group.Name); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if group.MatchRegex != "" {
		_, err := regexp2.Compile(group.MatchRegex, regexp2.ECMAScript)
		if err != nil {
			resp.Error(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := op.GroupCreate(&group, c.Request.Context()); err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, group)
}

func updateGroup(c *gin.Context) {
	var req model.GroupUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.Name != nil {
		if err := validateGroupName(*req.Name); err != nil {
			resp.Error(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.MatchRegex != nil {
		_, err := regexp2.Compile(*req.MatchRegex, regexp2.ECMAScript)
		if err != nil {
			resp.Error(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	group, err := op.GroupUpdate(&req, c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, group)
}

func deleteGroup(c *gin.Context) {
	id := c.Param("id")
	idNum, err := strconv.Atoi(id)
	if err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := op.GroupDel(idNum, c.Request.Context()); err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, "group deleted successfully")
}

type groupItemTestResponse struct {
	ItemID       int                         `json:"item_id"`
	GroupID      int                         `json:"group_id"`
	ChannelID    int                         `json:"channel_id"`
	ModelName    string                      `json:"model_name"`
	Passed       bool                        `json:"passed"`
	Error        string                      `json:"error,omitempty"`
	Delay        int                         `json:"delay,omitempty"`
	Source       model.GroupItemResultSource `json:"source"`
	ObservedAt   int64                       `json:"observed_at"`
	LatestStatus model.GroupItemResultStatus `json:"latest_status"`
}

func runGroupItemManualTest(item *model.GroupItem, c *gin.Context) (*groupItemTestResponse, error) {
	channel, err := op.ChannelGet(item.ChannelID, c.Request.Context())
	if err != nil {
		return nil, err
	}
	result := runChannelModelTest(c.Request.Context(), channel, channel.Type, item.ModelName)
	observedAt := time.Now().Unix()
	latestStatus := model.GroupItemResultStatusFailed
	if result.Passed {
		latestStatus = model.GroupItemResultStatusSuccess
	}
	if err := op.GroupItemUpdateLatestResult(item.ID, op.GroupItemLatestResult{
		Status:     latestStatus,
		Error:      result.Error,
		Delay:      result.Delay,
		Source:     model.GroupItemResultSourceManualTest,
		ObservedAt: observedAt,
	}, c.Request.Context()); err != nil {
		return nil, err
	}
	return &groupItemTestResponse{
		ItemID:       item.ID,
		GroupID:      item.GroupID,
		ChannelID:    item.ChannelID,
		ModelName:    item.ModelName,
		Passed:       result.Passed,
		Error:        result.Error,
		Delay:        result.Delay,
		Source:       model.GroupItemResultSourceManualTest,
		ObservedAt:   observedAt,
		LatestStatus: latestStatus,
	}, nil
}

func testGroup(c *gin.Context) {
	idNum, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
		return
	}
	if _, err := op.GroupGet(idNum, c.Request.Context()); err != nil {
		respondGroupTestError(c, err)
		return
	}
	items, err := op.GroupItemList(idNum, c.Request.Context())
	if err != nil {
		respondGroupTestError(c, err)
		return
	}
	results := make([]groupItemTestResponse, 0, len(items))
	for i := range items {
		result, runErr := runGroupItemManualTest(&items[i], c)
		if runErr != nil {
			respondGroupTestError(c, runErr)
			return
		}
		results = append(results, *result)
	}
	resp.Success(c, results)
}

func testGroupItem(c *gin.Context) {
	itemID, err := strconv.Atoi(c.Param("itemID"))
	if err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
		return
	}
	item, err := op.GroupItemGet(itemID, c.Request.Context())
	if err != nil {
		respondGroupTestError(c, err)
		return
	}
	result, err := runGroupItemManualTest(item, c)
	if err != nil {
		respondGroupTestError(c, err)
		return
	}
	resp.Success(c, result)
}
