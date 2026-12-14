package repository

import (
	"context"
	"fmt"
	"strings"
	"wechat-robot-client/model"

	"gorm.io/gorm"
)

type GlobalSettings struct {
	Ctx context.Context
	DB  *gorm.DB
}

func NewGlobalSettingsRepo(ctx context.Context, db *gorm.DB) *GlobalSettings {
	return &GlobalSettings{
		Ctx: ctx,
		DB:  db,
	}
}

func (respo *GlobalSettings) GetGlobalSettings() (*model.GlobalSettings, error) {
	var globalSettings model.GlobalSettings
	err := respo.DB.WithContext(respo.Ctx).First(&globalSettings).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &globalSettings, nil
}

func (respo *GlobalSettings) GetRandomOne() (*model.GlobalSettings, error) {
	var globalSettings model.GlobalSettings
	err := respo.DB.WithContext(respo.Ctx).First(&globalSettings).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &globalSettings, nil
}

func (respo *GlobalSettings) Create(data *model.GlobalSettings) error {
	return respo.DB.WithContext(respo.Ctx).Create(data).Error
}

func (respo *GlobalSettings) Update(data *model.GlobalSettings) error {
	query := respo.DB.WithContext(respo.Ctx).Model(&model.GlobalSettings{}).Where("id = ?", data.ID)
	if data.SubmittedFields == nil {
		return query.Omit("friend_sync_cron").Updates(data).Error
	}

	statement := &gorm.Statement{DB: respo.DB}
	if err := statement.Parse(data); err != nil {
		return fmt.Errorf("解析全局设置字段失败: %w", err)
	}
	columns := make([]string, 0, len(data.SubmittedFields))
	for _, field := range statement.Schema.Fields {
		if field.DBName == "" || field.DBName == "id" || field.DBName == "friend_sync_cron" {
			continue
		}
		jsonName := strings.Split(field.Tag.Get("json"), ",")[0]
		if _, submitted := data.SubmittedFields[jsonName]; submitted {
			columns = append(columns, field.DBName)
		}
	}
	if len(columns) == 0 {
		return nil
	}
	return query.Select(columns).Updates(data).Error
}
