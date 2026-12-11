package repository

import (
	"errors"
	"gorm.io/gorm"
	"wechat-robot-client/model"
)

func (r *CodexRM) Group(id string) (*model.CodexRMGroup, error) {
	row := model.CodexRMGroup{GroupID: id, Trigger: "mention", Session: "shared", Mode: "text"}
	err := r.DB.WithContext(r.Ctx).First(&row, "group_id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = nil
	}
	return &row, err
}

func (r *CodexRM) EnabledGroups() ([]model.CodexRMGroup, error) {
	var rows []model.CodexRMGroup
	err := r.DB.WithContext(r.Ctx).Where("enabled = ?", true).Find(&rows).Error
	return rows, err
}

func (r *CodexRM) SaveGroup(group *model.CodexRMGroup) error {
	return r.DB.WithContext(r.Ctx).Save(group).Error
}
