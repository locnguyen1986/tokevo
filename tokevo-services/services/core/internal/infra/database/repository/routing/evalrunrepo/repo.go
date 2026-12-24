package evalrunrepo

import (
	"context"
	"encoding/json"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/routing/evalrun"
)

type PostgresRepository struct {
	db *gorm.DB
}

func NewPostgresRepository(db *gorm.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

var _ evalrun.Repository = (*PostgresRepository)(nil)

type runRow struct {
	ID            uint             `gorm:"column:id;primaryKey"`
	PublicID      string           `gorm:"column:public_id"`
	Name          string           `gorm:"column:name"`
	SetDigest     string           `gorm:"column:set_digest"`
	PolicyVersion *int             `gorm:"column:policy_version"`
	JudgeModel    string           `gorm:"column:judge_model"`
	JudgeCostUSD  *decimal.Decimal `gorm:"column:judge_cost_usd"`
	CaseCount     int              `gorm:"column:case_count"`
	Candidates    string           `gorm:"column:candidates"`
	Results       string           `gorm:"column:results"`
	CreatedBy     *uint            `gorm:"column:created_by"`
	CreatedAt     time.Time        `gorm:"column:created_at"`
}

func (runRow) TableName() string { return "eval_runs" }

func (r runRow) toDomain() (evalrun.Run, error) {
	run := evalrun.Run{ID: r.PublicID, Name: r.Name, SetDigest: r.SetDigest, PolicyVersion: r.PolicyVersion, JudgeModel: r.JudgeModel,
		JudgeCostUSD: r.JudgeCostUSD, Cases: r.CaseCount, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}
	if err := json.Unmarshal([]byte(r.Candidates), &run.Candidates); err != nil {
		return run, err
	}
	if r.Results == "" {
		return run, nil
	}
	return run, json.Unmarshal([]byte(r.Results), &run.Results)
}

func failed(ctx context.Context, err error, message, uuid string) error {
	return platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err, message, uuid)
}

func (r *PostgresRepository) Create(ctx context.Context, run *evalrun.Run) error {
	candidates, err := json.Marshal(run.Candidates)
	if err != nil {
		return failed(ctx, err, "failed to encode the candidates of an evaluation", "5d0c7e12-93b4-4c6a-8f21-7a9e4b1d2c01")
	}
	results, err := json.Marshal(run.Results)
	if err != nil {
		return failed(ctx, err, "failed to encode the results of an evaluation", "5d0c7e12-93b4-4c6a-8f21-7a9e4b1d2c02")
	}
	row := runRow{PublicID: run.ID, Name: run.Name, SetDigest: run.SetDigest, PolicyVersion: run.PolicyVersion, JudgeModel: run.JudgeModel,
		JudgeCostUSD: run.JudgeCostUSD, CaseCount: run.Cases, Candidates: string(candidates), Results: string(results),
		CreatedBy: run.CreatedBy, CreatedAt: run.CreatedAt}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return failed(ctx, err, "failed to save an evaluation", "5d0c7e12-93b4-4c6a-8f21-7a9e4b1d2c03")
	}
	return nil
}

func (r *PostgresRepository) List(ctx context.Context, name string, limit int) ([]evalrun.Run, error) {
	q := r.db.WithContext(ctx).Omit("results").Order("created_at DESC, id DESC").Limit(limit)
	if name != "" {
		q = q.Where("name = ?", name)
	}
	var rows []runRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, failed(ctx, err, "failed to list evaluations", "5d0c7e12-93b4-4c6a-8f21-7a9e4b1d2c04")
	}
	out := make([]evalrun.Run, 0, len(rows))
	for _, row := range rows {
		run, err := row.toDomain()
		if err != nil {
			return nil, failed(ctx, err, "a stored evaluation cannot be read", "5d0c7e12-93b4-4c6a-8f21-7a9e4b1d2c05")
		}
		out = append(out, run)
	}
	return out, nil
}

func (r *PostgresRepository) Get(ctx context.Context, id string) (*evalrun.Run, error) {
	var rows []runRow
	if err := r.db.WithContext(ctx).Where("public_id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return nil, failed(ctx, err, "failed to read an evaluation", "5d0c7e12-93b4-4c6a-8f21-7a9e4b1d2c06")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	run, err := rows[0].toDomain()
	if err != nil {
		return nil, failed(ctx, err, "a stored evaluation cannot be read", "5d0c7e12-93b4-4c6a-8f21-7a9e4b1d2c07")
	}
	return &run, nil
}

func (r *PostgresRepository) Delete(ctx context.Context, id string) (bool, error) {
	res := r.db.WithContext(ctx).Where("public_id = ?", id).Delete(&runRow{})
	if res.Error != nil {
		return false, failed(ctx, res.Error, "failed to delete an evaluation", "5d0c7e12-93b4-4c6a-8f21-7a9e4b1d2c08")
	}
	return res.RowsAffected > 0, nil
}
