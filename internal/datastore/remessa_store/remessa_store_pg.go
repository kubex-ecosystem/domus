package remessastore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kubex-ecosystem/domus/internal/execution"
	t "github.com/kubex-ecosystem/domus/internal/types"
)

type pgRemessaStore struct {
	exec execution.PGExecutor
}

func NewPGRemessaStore(exec execution.PGExecutor) RemessaStore {
	return &pgRemessaStore{exec: exec}
}

const remessaCols = `id, tenant_id, numero, ordem_venda, data_carregamento, operador_logistico,
	local_expedicao, cliente, cliente_bp, cnpj_depositante, itens, problemas, status,
	entrada, arquivo, assinatura, erp_ref, chave_nf, created_at, updated_at`

func (s *pgRemessaStore) Get(ctx context.Context, tenantID, numero string) (*Remessa, error) {
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(numero) == "" {
		return nil, nil
	}
	row := s.exec.QueryRow(ctx, `SELECT `+remessaCols+`
		FROM gnyx_armazenagem.remessas WHERE tenant_id = $1 AND numero = $2`, tenantID, numero)
	r, err := scanRemessa(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get remessa: %w", err)
	}
	return r, nil
}

func (s *pgRemessaStore) Upsert(ctx context.Context, r *Remessa) (*Remessa, error) {
	if r == nil || strings.TrimSpace(r.TenantID) == "" || strings.TrimSpace(r.Numero) == "" {
		return nil, fmt.Errorf("tenant_id e numero são obrigatórios: %w", t.ErrInvalidInput)
	}
	switch r.Status {
	case StatusInvalida, StatusPendente, StatusPronta:
	default:
		// Enviada/faturada/erro/cancelada só se chega por MudarStatus.
		return nil, fmt.Errorf("upsert só grava remessa em aberto (veio %q): %w", r.Status, t.ErrInvalidInput)
	}
	itens, err := json.Marshal(nonNil(r.Itens))
	if err != nil {
		return nil, err
	}
	probs, err := json.Marshal(nonNil(r.Problemas))
	if err != nil {
		return nil, err
	}
	// O WHERE do DO UPDATE é a regra de duplicidade: remessa travada não é
	// tocada e o RETURNING volta vazio. Sem janela entre ler e gravar.
	row := s.exec.QueryRow(ctx, `
		INSERT INTO gnyx_armazenagem.remessas AS r
			(tenant_id, numero, ordem_venda, data_carregamento, operador_logistico, local_expedicao,
			 cliente, cliente_bp, cnpj_depositante, itens, problemas, status, entrada, arquivo, assinatura)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (tenant_id, numero) DO UPDATE SET
			ordem_venda = EXCLUDED.ordem_venda, data_carregamento = EXCLUDED.data_carregamento,
			operador_logistico = EXCLUDED.operador_logistico, local_expedicao = EXCLUDED.local_expedicao,
			cliente = EXCLUDED.cliente, cliente_bp = EXCLUDED.cliente_bp, cnpj_depositante = EXCLUDED.cnpj_depositante,
			itens = EXCLUDED.itens, problemas = EXCLUDED.problemas, status = EXCLUDED.status,
			entrada = EXCLUDED.entrada, arquivo = EXCLUDED.arquivo, assinatura = EXCLUDED.assinatura,
			updated_at = NOW()
		WHERE r.status NOT IN ('enviada','faturada','cancelada')
		RETURNING `+remessaCols,
		r.TenantID, r.Numero, r.OrdemVenda, r.DataCarregamento, r.OperadorLogistico, r.LocalExpedicao,
		r.Cliente, r.ClienteBP, r.CNPJDepositante, itens, probs, r.Status, r.Entrada, r.Arquivo, r.Assinatura,
	)
	out, err := scanRemessa(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w (remessa %s)", ErrRemessaTravada, r.Numero)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to upsert remessa: %w", err)
	}
	return out, nil
}

func (s *pgRemessaStore) MudarStatus(ctx context.Context, in *MudarStatusRemessaInput) (*Remessa, error) {
	if in == nil || strings.TrimSpace(in.TenantID) == "" || strings.TrimSpace(in.Numero) == "" {
		return nil, fmt.Errorf("tenant_id e numero são obrigatórios: %w", t.ErrInvalidInput)
	}
	origens, ok := origensPermitidas[in.Status]
	if !ok {
		return nil, fmt.Errorf("status %q desconhecido: %w", in.Status, t.ErrInvalidInput)
	}
	row := s.exec.QueryRow(ctx, `
		UPDATE gnyx_armazenagem.remessas SET
			status = $3,
			erp_ref  = CASE WHEN $4 = '' THEN erp_ref  ELSE $4 END,
			chave_nf = CASE WHEN $5 = '' THEN chave_nf ELSE $5 END,
			updated_at = NOW()
		WHERE tenant_id = $1 AND numero = $2 AND status = ANY($6)
		RETURNING `+remessaCols,
		in.TenantID, in.Numero, in.Status, in.ErpRef, in.ChaveNF, origens,
	)
	out, err := scanRemessa(row)
	if err == nil {
		return out, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("failed to update remessa status: %w", err)
	}
	// Nenhuma linha: ou não existe, ou a transição não vale.
	cur, gerr := s.Get(ctx, in.TenantID, in.Numero)
	if gerr != nil {
		return nil, gerr
	}
	if cur == nil {
		return nil, nil
	}
	return nil, fmt.Errorf("%w: %s → %s", ErrTransicaoInvalida, cur.Status, in.Status)
}

func (s *pgRemessaStore) List(ctx context.Context, f *RemessaFilters) (*t.PaginatedResult[Remessa], error) {
	if f == nil || strings.TrimSpace(f.TenantID) == "" {
		return nil, fmt.Errorf("tenant_id é obrigatório: %w", t.ErrInvalidInput)
	}
	page, limit := f.Page, f.Limit
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 500 {
		limit = 50
	}
	where, args := "WHERE tenant_id = $1", []any{f.TenantID}
	if len(f.Status) > 0 {
		where += " AND status = ANY($2)"
		args = append(args, f.Status)
	}
	var total int64
	if err := s.exec.QueryRow(ctx, `SELECT COUNT(*) FROM gnyx_armazenagem.remessas `+where, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("failed to count remessas: %w", err)
	}
	n := len(args)
	args = append(args, limit, (page-1)*limit)
	rows, err := s.exec.Query(ctx, fmt.Sprintf(`SELECT %s FROM gnyx_armazenagem.remessas %s
		ORDER BY updated_at DESC, numero LIMIT $%d OFFSET $%d`, remessaCols, where, n+1, n+2), args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list remessas: %w", err)
	}
	defer rows.Close()
	data := []Remessa{}
	for rows.Next() {
		r, err := scanRemessa(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan remessa: %w", err)
		}
		data = append(data, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	pages := int(total) / limit
	if int(total)%limit > 0 {
		pages++
	}
	return &t.PaginatedResult[Remessa]{Data: data, Total: total, Page: page, Limit: limit, TotalPages: pages}, nil
}

func scanRemessa(sc interface{ Scan(...any) error }) (*Remessa, error) {
	var r Remessa
	var itens, probs []byte
	var created, updated time.Time
	err := sc.Scan(&r.ID, &r.TenantID, &r.Numero, &r.OrdemVenda, &r.DataCarregamento, &r.OperadorLogistico,
		&r.LocalExpedicao, &r.Cliente, &r.ClienteBP, &r.CNPJDepositante, &itens, &probs, &r.Status,
		&r.Entrada, &r.Arquivo, &r.Assinatura, &r.ErpRef, &r.ChaveNF, &created, &updated)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(itens, &r.Itens); err != nil {
		return nil, fmt.Errorf("itens: %w", err)
	}
	if err := json.Unmarshal(probs, &r.Problemas); err != nil {
		return nil, fmt.Errorf("problemas: %w", err)
	}
	r.CreatedAt, r.UpdatedAt = &created, &updated
	return &r, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (s *pgRemessaStore) GetType() (reflect.Type, string, error) {
	return reflect.TypeFor[Remessa](), "pg_remessa_store", nil
}
func (s *pgRemessaStore) GetName() string { return "pg_remessa_store" }
func (s *pgRemessaStore) Name() string    { return "remessa" }
func (s *pgRemessaStore) Validate() error {
	if s.exec == nil {
		return errors.New("PGExecutor is nil")
	}
	return nil
}
func (s *pgRemessaStore) Close() error { return nil }
