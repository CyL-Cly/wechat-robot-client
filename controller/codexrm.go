package controller

import (
	"errors"
	"wechat-robot-client/model"

	"wechat-robot-client/pkg/appx"
	"wechat-robot-client/service"

	"github.com/gin-gonic/gin"
)

type CodexRM struct{}

func NewCodexRMController() *CodexRM { return &CodexRM{} }

func (ct *CodexRM) GetSettings(c *gin.Context) {
	resp := appx.NewResponse(c)
	view, err := service.CodexRM().View()
	if err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(view)
}

func (ct *CodexRM) SaveSettings(c *gin.Context) {
	var req struct {
		Enabled        bool   `json:"enabled"`
		ServerURL      string `json:"server_url"`
		WorkspaceAlias string `json:"workspace_alias"`
	}
	resp := appx.NewResponse(c)
	if ok, err := appx.BindAndValid(c, &req); !ok || err != nil {
		resp.ToErrorResponse(errors.New("参数错误"))
		return
	}
	if err := service.CodexRM().SaveSettings(req.Enabled, req.ServerURL, req.WorkspaceAlias); err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(nil)
}

func (ct *CodexRM) Pair(c *gin.Context) {
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	resp := appx.NewResponse(c)
	if ok, err := appx.BindAndValid(c, &req); !ok || err != nil {
		resp.ToErrorResponse(errors.New("参数错误"))
		return
	}
	if err := service.CodexRM().Pair(req.Code); err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(nil)
}

func (ct *CodexRM) Revoke(c *gin.Context) {
	resp := appx.NewResponse(c)
	if err := service.CodexRM().Revoke(); err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(nil)
}

func (ct *CodexRM) Commands(c *gin.Context) {
	resp := appx.NewResponse(c)
	rows, err := service.CodexRM().Commands()
	if err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(rows)
}

func (ct *CodexRM) SaveCommand(c *gin.Context) {
	var req service.CodexRMCommandInput
	resp := appx.NewResponse(c)
	if ok, err := appx.BindAndValid(c, &req); !ok || err != nil {
		resp.ToErrorResponse(errors.New("参数错误"))
		return
	}
	if err := service.CodexRM().SaveWebCommand(req); err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(nil)
}

func (ct *CodexRM) SetCommandEnabled(c *gin.Context) {
	var req struct {
		Name    string `json:"name" binding:"required"`
		Enabled bool   `json:"enabled"`
	}
	resp := appx.NewResponse(c)
	if ok, err := appx.BindAndValid(c, &req); !ok || err != nil {
		resp.ToErrorResponse(errors.New("参数错误"))
		return
	}
	if err := service.CodexRM().SetCommandEnabled(req.Name, req.Enabled); err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(nil)
}

func (ct *CodexRM) SetCommandUsers(c *gin.Context) {
	var req struct {
		Name      string   `json:"name" binding:"required"`
		WeChatIDs []string `json:"wechat_ids"`
	}
	resp := appx.NewResponse(c)
	if ok, err := appx.BindAndValid(c, &req); !ok || err != nil {
		resp.ToErrorResponse(errors.New("参数错误"))
		return
	}
	if err := service.CodexRM().SetCommandUsers(req.Name, req.WeChatIDs); err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(nil)
}

func (ct *CodexRM) GetAccess(c *gin.Context) {
	resp := appx.NewResponse(c)
	wxid := c.Query("wechat_id")
	if wxid == "" {
		resp.ToErrorResponse(errors.New("参数错误"))
		return
	}
	view, err := service.CodexRM().Access(wxid)
	if err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(view)
}

func (ct *CodexRM) SaveAccess(c *gin.Context) {
	var req struct {
		*model.CodexRMProfile
		WeChatID string   `json:"wechat_id" binding:"required"`
		Enabled  bool     `json:"enabled"`
		Mode     string   `json:"mode"`
		Commands []string `json:"commands"`
	}
	resp := appx.NewResponse(c)
	if ok, err := appx.BindAndValid(c, &req); !ok || err != nil {
		resp.ToErrorResponse(errors.New("参数错误"))
		return
	}
	if err := service.CodexRM().SaveAccess(req.WeChatID, req.Enabled, req.Mode, req.Commands, req.CodexRMProfile); err != nil {
		resp.ToErrorResponse(err)
		return
	}
	resp.ToResponse(nil)
}
