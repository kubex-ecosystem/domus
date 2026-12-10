package schemas

import (
	"github.com/kubex-ecosystem/domus/internal/extensions"
)

func init() {
	extensions.Global.Register(&GnyxArmazenagemSchema{})
}

// GnyxArmazenagemSchema guarda as remessas SAP que viram NF de retorno de
// armazenagem (fluxo ICONIC / operador logístico). Uma linha por remessa:
// (tenant_id, numero) é a chave de duplicidade — uma remessa nunca gera dois
// pedidos no ERP. Itens e problemas vão em JSONB porque são substituídos
// inteiros a cada reimportação da planilha.
type GnyxArmazenagemSchema struct{}

func (s *GnyxArmazenagemSchema) ID() string { return "gnyx_armazenagem_schema" }

func (s *GnyxArmazenagemSchema) Dependencies() []string { return nil }

// Statements é o DDL do schema. Exposto para o teste de integração do store.
func (s *GnyxArmazenagemSchema) Statements() []string { return ArmazenagemDDL }

// ArmazenagemDDL é idempotente (IF NOT EXISTS).
var ArmazenagemDDL = []string{
	`CREATE SCHEMA IF NOT EXISTS gnyx_armazenagem`,

	`CREATE TABLE IF NOT EXISTS gnyx_armazenagem.remessas (
		id                 UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
		tenant_id          TEXT        NOT NULL,
		numero             TEXT        NOT NULL,
		ordem_venda        TEXT        NOT NULL DEFAULT '',
		data_carregamento  DATE,
		operador_logistico TEXT        NOT NULL DEFAULT '',
		local_expedicao    TEXT        NOT NULL DEFAULT '',
		cliente            TEXT        NOT NULL DEFAULT '',
		cliente_bp         TEXT        NOT NULL DEFAULT '',
		cnpj_depositante   TEXT        NOT NULL DEFAULT '',
		itens              JSONB       NOT NULL DEFAULT '[]'::jsonb,
		problemas          JSONB       NOT NULL DEFAULT '[]'::jsonb,
		status             TEXT        NOT NULL
			CHECK (status IN ('invalida','pendente','pronta','enviada','faturada','erro','cancelada')),
		entrada            TEXT        NOT NULL DEFAULT '',
		arquivo            TEXT        NOT NULL DEFAULT '',
		assinatura         TEXT        NOT NULL DEFAULT '',
		erp_ref            TEXT        NOT NULL DEFAULT '',
		chave_nf           TEXT        NOT NULL DEFAULT '',
		created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		UNIQUE (tenant_id, numero)
	)`,

	`CREATE INDEX IF NOT EXISTS idx_gnyx_armazenagem_remessas_tenant_status
		ON gnyx_armazenagem.remessas (tenant_id, status, updated_at DESC)`,
}
