package controller

import (
	"errors"
	"github.com/gin-gonic/gin"
	"wechat-robot-client/model"
	"wechat-robot-client/pkg/appx"
	"wechat-robot-client/service"
)

func (ct *CodexRM) Group(c *gin.Context) {
	resp := appx.NewResponse(c)
	row, err := service.CodexRM().Group(c.Query("group_id"))
	if err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(row)
}

func (ct *CodexRM) SaveGroup(c *gin.Context) {
	resp := appx.NewResponse(c)
	var row model.CodexRMGroup
	if ok, err := appx.BindAndValid(c, &row); !ok || err != nil {
		resp.ToErrorResponse(errors.New("群设置无效"))
		return
	}
	if err := service.CodexRM().SaveGroup(row); err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(nil)
}

func (ct *CodexRM) Capabilities(c *gin.Context) {
	appx.NewResponse(c).ToResponse(map[string]bool{"groupChat": true, "fileContext": true, "codexOnly": true, "groupNoticeFormats": true})
}

func (ct *CodexRM) Groups(c *gin.Context) {
	resp := appx.NewResponse(c)
	rows, err := service.CodexRM().EnabledGroups()
	if err != nil {
		resp.ToErrorResponse(err)
		return
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.GroupID)
	}
	resp.ToResponse(ids)
}
