package repository

import (
	"context"
	"errors"
	"time"

	"wechat-robot-client/model"

	"gorm.io/gorm"
)

type CodexRM struct {
	Ctx context.Context
	DB  *gorm.DB
}

func NewCodexRMRepo(ctx context.Context, db *gorm.DB) *CodexRM {
	return &CodexRM{Ctx: ctx, DB: db}
}

func (r *CodexRM) Settings() (*model.CodexRMSettings, error) {
	var row model.CodexRMSettings
	err := r.DB.WithContext(r.Ctx).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = model.CodexRMSettings{UpdatedAt: time.Now().Unix()}
		if err = r.DB.WithContext(r.Ctx).Create(&row).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *CodexRM) SaveSettings(row *model.CodexRMSettings) error {
	row.UpdatedAt = time.Now().Unix()
	return r.DB.WithContext(r.Ctx).Save(row).Error
}

func (r *CodexRM) Commands() ([]model.CodexRMCommand, error) {
	var rows []model.CodexRMCommand
	err := r.DB.WithContext(r.Ctx).Order("name asc").Find(&rows).Error
	return rows, err
}

func (r *CodexRM) CommandByName(name string) (*model.CodexRMCommand, error) {
	var row model.CodexRMCommand
	err := r.DB.WithContext(r.Ctx).Where("name = ?", name).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (r *CodexRM) SaveCommand(row *model.CodexRMCommand) error {
	return r.DB.WithContext(r.Ctx).Save(row).Error
}

func (r *CodexRM) Grants(wxid string) ([]model.CodexRMGrant, error) {
	var rows []model.CodexRMGrant
	err := r.DB.WithContext(r.Ctx).Where("wechat_id = ?", wxid).Find(&rows).Error
	return rows, err
}

func (r *CodexRM) AllGrants() ([]model.CodexRMGrant, error) {
	var rows []model.CodexRMGrant
	err := r.DB.WithContext(r.Ctx).Find(&rows).Error
	return rows, err
}

func (r *CodexRM) ReplaceGrants(command string, wxids []string) error {
	return r.DB.WithContext(r.Ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("command_name = ?", command).Delete(&model.CodexRMGrant{}).Error; err != nil {
			return err
		}
		for _, wxid := range wxids {
			if wxid == "" {
				continue
			}
			if err := tx.Create(&model.CodexRMGrant{WeChatID: wxid, CommandName: command}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *CodexRM) ReplaceUserGrants(wxid string, commands []string) error {
	return r.DB.WithContext(r.Ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("wechat_id = ?", wxid).Delete(&model.CodexRMGrant{}).Error; err != nil {
			return err
		}
		for _, name := range commands {
			if name == "" {
				continue
			}
			if err := tx.Create(&model.CodexRMGrant{WeChatID: wxid, CommandName: name}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *CodexRM) Access(wxid string) (*model.CodexRMAccess, error) {
	var row model.CodexRMAccess
	err := r.DB.WithContext(r.Ctx).Where("wechat_id = ?", wxid).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (r *CodexRM) AllAccess() ([]model.CodexRMAccess, error) {
	var rows []model.CodexRMAccess
	return rows, r.DB.WithContext(r.Ctx).Find(&rows).Error
}

func (r *CodexRM) SaveAccess(row *model.CodexRMAccess) error {
	return r.DB.WithContext(r.Ctx).Save(row).Error
}

func (r *CodexRM) Session(wxid string) (*model.CodexRMSession, error) {
	var row model.CodexRMSession
	err := r.DB.WithContext(r.Ctx).Where("wechat_id = ?", wxid).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &model.CodexRMSession{WeChatID: wxid, Status: "idle"}, nil
	}
	return &row, err
}

func (r *CodexRM) SaveSession(row *model.CodexRMSession) error {
	row.UpdatedAt = time.Now().Unix()
	return r.DB.WithContext(r.Ctx).Save(row).Error
}

func (r *CodexRM) ClearSessionTurn(row *model.CodexRMSession) error {
	return r.DB.WithContext(r.Ctx).Model(&model.CodexRMSession{}).
		Where("wechat_id = ? AND thread_id = ? AND turn_id = ?", row.WeChatID, row.ThreadID, row.TurnID).
		Updates(map[string]any{"status": "idle", "turn_id": "", "updated_at": time.Now().Unix()}).Error
}

func (r *CodexRM) BeginReceipt(msgID int64, wxid, command string) (bool, error) {
	row := model.CodexRMReceipt{MsgID: msgID, WeChatID: wxid, CommandName: command, State: "accepted", UpdatedAt: time.Now().Unix()}
	err := r.DB.WithContext(r.Ctx).Create(&row).Error
	if err == nil {
		return false, nil
	}
	var existing model.CodexRMReceipt
	if r.DB.WithContext(r.Ctx).Where("msg_id = ?", msgID).First(&existing).Error == nil {
		return true, nil
	}
	return false, err
}

func (r *CodexRM) FinishReceipt(msgID int64, state, reply string) error {
	return r.DB.WithContext(r.Ctx).Model(&model.CodexRMReceipt{}).Where("msg_id = ?", msgID).Updates(map[string]any{
		"state": state, "reply": reply, "updated_at": time.Now().Unix(),
	}).Error
}

func (r *CodexRM) Receipt(msgID int64) (*model.CodexRMReceipt, error) {
	var row model.CodexRMReceipt
	err := r.DB.WithContext(r.Ctx).Where("msg_id = ?", msgID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (r *CodexRM) MarkUncertainSessions() error {
	return r.DB.WithContext(r.Ctx).Model(&model.CodexRMSession{}).Where("status = ?", "running").Updates(map[string]any{
		"status": "uncertain", "updated_at": time.Now().Unix(),
	}).Error
}

func (r *CodexRM) SaveAccessAndGrants(wxid string, enabled bool, mode string, profile *model.CodexRMProfile, commands []string) error {
	return r.DB.WithContext(r.Ctx).Transaction(func(tx *gorm.DB) error {
		scoped := NewCodexRMRepo(r.Ctx, tx)
		row, err := scoped.Access(wxid)
		if err != nil {
			return err
		}
		if row == nil {
			row = &model.CodexRMAccess{WeChatID: wxid}
		}
		row.Enabled, row.Mode = enabled, mode
		if profile != nil {
			row.CodexRMProfile = *profile
		}
		if err = scoped.SaveAccess(row); err != nil {
			return err
		}
		return scoped.ReplaceUserGrants(wxid, commands)
	})
}
