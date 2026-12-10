package remessastore

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubex-ecosystem/domus/internal/execution"
	"github.com/kubex-ecosystem/domus/internal/extensions/schemas"
)

// Teste de integração contra Postgres de verdade. Só roda com
// DOMUS_REMESSA_TEST_PG_DSN definido, e o banco precisa ser descartável: o
// teste apaga e recria o schema gnyx_armazenagem.
//
//	DOMUS_REMESSA_TEST_PG_DSN=postgres://postgres@localhost:5432/postgres go test ./internal/datastore/remessa_store/
//
// Usa o mesmo DDL que a extensão registra (schemas.ArmazenagemDDL).
func pgDeTeste(t *testing.T) RemessaStore {
	t.Helper()
	dsn := os.Getenv("DOMUS_REMESSA_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("DOMUS_REMESSA_TEST_PG_DSN não definido")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `DROP SCHEMA IF EXISTS gnyx_armazenagem CASCADE`); err != nil {
		t.Fatal(err)
	}
	for _, st := range schemas.ArmazenagemDDL {
		if _, err := pool.Exec(ctx, st); err != nil {
			t.Fatalf("ddl: %v", err)
		}
	}
	return NewPGRemessaStore(execution.NewPGExecutor(pool))
}

func f(v float64) *float64 { return &v }

func TestRemessaStore_CicloCompleto(t *testing.T) {
	s := pgDeTeste(t)
	ctx := context.Background()
	data := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)

	r := &Remessa{
		TenantID: "bellog", Numero: "80000198", OrdemVenda: "263", DataCarregamento: &data,
		Cliente: "EXPRESSOLIMA TRANSP LTDA", ClienteBP: "0040018094",
		Itens: []RemessaItem{
			{Linha: 3, Produto: "31236922", Unidade: "BB", Rejeitado: true},
			{Linha: 4, Produto: "31236910", Unidade: "TA", Rejeitado: true},
		},
		Problemas: []RemessaProblema{{Linha: 3, Campo: "quantidade", Nivel: "erro", Motivo: "quantidade não informada"}},
		Status:    StatusInvalida, Entrada: "upload", Arquivo: "Relatório de remessa.xlsx", Assinatura: "a1",
	}
	got, err := s.Upsert(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == "" || len(got.Itens) != 2 || got.Status != StatusInvalida || !got.DataCarregamento.Equal(data) {
		t.Fatalf("upsert = %+v", got)
	}

	// Planilha corrigida: mesma remessa, agora pronta. Substitui, mantém o id.
	r.Itens = []RemessaItem{{Linha: 3, Produto: "31236922", Unidade: "BB", Quantidade: f(2)}, {Linha: 4, Produto: "31236910", Unidade: "TA", Quantidade: f(1.5)}}
	r.Problemas, r.Status, r.Assinatura = nil, StatusPronta, "a2"
	got2, err := s.Upsert(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if got2.ID != got.ID || got2.Status != StatusPronta || *got2.Itens[1].Quantidade != 1.5 || len(got2.Problemas) != 0 {
		t.Fatalf("reimportação = %+v", got2)
	}

	// Pendente → faturada não vale.
	if _, err := s.MudarStatus(ctx, &MudarStatusRemessaInput{TenantID: "bellog", Numero: "80000198", Status: StatusFaturada}); !errors.Is(err, ErrTransicaoInvalida) {
		t.Fatalf("pronta → faturada: err = %v", err)
	}
	env, err := s.MudarStatus(ctx, &MudarStatusRemessaInput{TenantID: "bellog", Numero: "80000198", Status: StatusEnviada, ErpRef: "NUNOTA 4567"})
	if err != nil || env.Status != StatusEnviada || env.ErpRef != "NUNOTA 4567" {
		t.Fatalf("enviada: %+v %v", env, err)
	}

	// Duplicidade: nova planilha com a mesma remessa não sobrescreve a enviada.
	if _, err := s.Upsert(ctx, r); !errors.Is(err, ErrRemessaTravada) {
		t.Fatalf("upsert sobre enviada: err = %v", err)
	}
	cur, _ := s.Get(ctx, "bellog", "80000198")
	if cur.Status != StatusEnviada || cur.ErpRef != "NUNOTA 4567" {
		t.Fatalf("enviada foi alterada: %+v", cur)
	}

	fat, err := s.MudarStatus(ctx, &MudarStatusRemessaInput{TenantID: "bellog", Numero: "80000198", Status: StatusFaturada, ChaveNF: "31261211517243000460550010000000011000000010"})
	if err != nil || fat.ErpRef != "NUNOTA 4567" || fat.ChaveNF == "" {
		t.Fatalf("faturada: %+v %v", fat, err)
	}

	// Isolamento por tenant e inexistente.
	if x, _ := s.Get(ctx, "outro", "80000198"); x != nil {
		t.Fatalf("tenant cruzado enxergou a remessa")
	}
	if x, err := s.MudarStatus(ctx, &MudarStatusRemessaInput{TenantID: "outro", Numero: "80000198", Status: StatusCancelada}); x != nil || err != nil {
		t.Fatalf("tenant cruzado: %+v %v", x, err)
	}

	if _, err := s.Upsert(ctx, &Remessa{TenantID: "bellog", Numero: "80000201", Status: StatusPendente, ClienteBP: "0040014173"}); err != nil {
		t.Fatal(err)
	}
	lst, err := s.List(ctx, &RemessaFilters{TenantID: "bellog", Status: []string{StatusPendente}})
	if err != nil || lst.Total != 1 || lst.Data[0].Numero != "80000201" {
		t.Fatalf("list: %+v %v", lst, err)
	}

	// Upsert não aceita status que só se alcança por transição.
	if _, err := s.Upsert(ctx, &Remessa{TenantID: "bellog", Numero: "1", Status: StatusEnviada}); err == nil {
		t.Fatalf("upsert com status enviada deveria falhar")
	}
}

func TestTransicaoValida(t *testing.T) {
	ok := [][2]string{{StatusPendente, StatusPronta}, {StatusPronta, StatusEnviada}, {StatusErro, StatusEnviada}, {StatusEnviada, StatusFaturada}, {StatusEnviada, StatusCancelada}}
	nok := [][2]string{{StatusPendente, StatusEnviada}, {StatusFaturada, StatusCancelada}, {StatusEnviada, StatusPronta}, {StatusCancelada, StatusPronta}}
	for _, c := range ok {
		if !TransicaoValida(c[0], c[1]) {
			t.Errorf("%s → %s deveria valer", c[0], c[1])
		}
	}
	for _, c := range nok {
		if TransicaoValida(c[0], c[1]) {
			t.Errorf("%s → %s não deveria valer", c[0], c[1])
		}
	}
}
