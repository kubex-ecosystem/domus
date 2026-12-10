// Package remessastore persiste remessas SAP do fluxo de retorno de armazenagem
// (ICONIC / operador logístico). O gnyx agrupa e valida; aqui só se guarda, com
// a regra de duplicidade e as transições de status garantidas no banco.
package remessastore

import (
	"context"
	"errors"
	"time"

	t "github.com/kubex-ecosystem/domus/internal/types"
)

// Status de uma remessa. Espelha o núcleo do gnyx (internal/features/remessas).
const (
	StatusInvalida  = "invalida"
	StatusPendente  = "pendente"
	StatusPronta    = "pronta"
	StatusEnviada   = "enviada"
	StatusFaturada  = "faturada"
	StatusErro      = "erro"
	StatusCancelada = "cancelada"
)

// ErrRemessaTravada: a remessa guardada já está enviada/faturada/cancelada e
// não pode ser sobrescrita por uma nova importação.
var ErrRemessaTravada = errors.New("remessa já enviada ao ERP; não pode ser sobrescrita")

// ErrTransicaoInvalida: a remessa não pode ir do status atual para o pedido.
var ErrTransicaoInvalida = errors.New("transição de status inválida")

// Travada diz se o status impede sobrescrever a remessa.
func Travada(status string) bool {
	return status == StatusEnviada || status == StatusFaturada || status == StatusCancelada
}

// origensPermitidas: de quais status se pode chegar a cada destino. É a mesma
// regra de TransicaoValida do gnyx, escrita como "quem pode virar X" para caber
// num UPDATE ... WHERE status = ANY(...) atômico.
var origensPermitidas = map[string][]string{
	StatusInvalida:  {StatusInvalida, StatusPendente, StatusPronta, StatusErro},
	StatusPendente:  {StatusInvalida, StatusPendente, StatusPronta, StatusErro},
	StatusPronta:    {StatusInvalida, StatusPendente, StatusPronta, StatusErro},
	StatusEnviada:   {StatusPronta, StatusErro, StatusEnviada},
	StatusErro:      {StatusPronta, StatusErro},
	StatusFaturada:  {StatusEnviada, StatusFaturada},
	StatusCancelada: {StatusInvalida, StatusPendente, StatusPronta, StatusErro, StatusEnviada, StatusCancelada},
}

// TransicaoValida diz se uma remessa pode ir de `de` para `para`.
func TransicaoValida(de, para string) bool {
	for _, s := range origensPermitidas[para] {
		if s == de {
			return true
		}
	}
	return false
}

// RemessaItem é uma linha da remessa (um produto).
type RemessaItem struct {
	Linha        int      `json:"linha,omitempty"`
	UnidadeFrete string   `json:"unidade_frete,omitempty"`
	Produto      string   `json:"produto"`
	Unidade      string   `json:"unidade"`
	Quantidade   *float64 `json:"quantidade,omitempty"`
	Peso         *float64 `json:"peso,omitempty"`
	UMPeso       string   `json:"um_peso,omitempty"`
	Volume       *float64 `json:"volume,omitempty"`
	ChaveNFRef   string   `json:"chave_nf_ref,omitempty"`
	FCI          string   `json:"fci,omitempty"`
	Origem       string   `json:"origem,omitempty"`
	Rejeitado    bool     `json:"rejeitado,omitempty"`
}

// RemessaProblema é um motivo de rejeição ou pendência.
type RemessaProblema struct {
	Linha  int    `json:"linha,omitempty"`
	Campo  string `json:"campo,omitempty"`
	Nivel  string `json:"nivel"`
	Motivo string `json:"motivo"`
}

// Remessa é uma remessa SAP: vira 1 pedido no ERP e 1 NF de retorno.
type Remessa struct {
	ID                string            `json:"id"`
	TenantID          string            `json:"tenant_id"`
	Numero            string            `json:"numero"`
	OrdemVenda        string            `json:"ordem_venda"`
	DataCarregamento  *time.Time        `json:"data_carregamento,omitempty"`
	OperadorLogistico string            `json:"operador_logistico"`
	LocalExpedicao    string            `json:"local_expedicao"`
	Cliente           string            `json:"cliente"`
	ClienteBP         string            `json:"cliente_bp"`
	CNPJDepositante   string            `json:"cnpj_depositante"`
	Itens             []RemessaItem     `json:"itens"`
	Problemas         []RemessaProblema `json:"problemas"`
	Status            string            `json:"status"`
	Entrada           string            `json:"entrada"`
	Arquivo           string            `json:"arquivo"`
	Assinatura        string            `json:"assinatura"`
	ErpRef            string            `json:"erp_ref"`
	ChaveNF           string            `json:"chave_nf"`
	CreatedAt         *time.Time        `json:"created_at,omitempty"`
	UpdatedAt         *time.Time        `json:"updated_at,omitempty"`
}

// MudarStatusRemessaInput aplica uma transição. ErpRef/ChaveNF vazios mantêm o guardado.
type MudarStatusRemessaInput struct {
	TenantID string `json:"tenant_id"`
	Numero   string `json:"numero"`
	Status   string `json:"status"`
	ErpRef   string `json:"erp_ref"`
	ChaveNF  string `json:"chave_nf"`
}

// RemessaFilters filtra a listagem. TenantID é obrigatório.
type RemessaFilters struct {
	TenantID string
	Status   []string
	Page     int
	Limit    int
}

type RemessaStore interface {
	t.StoreType

	// Get busca por (tenant, número). (nil, nil) se não existir.
	Get(ctx context.Context, tenantID, numero string) (*Remessa, error)
	// Upsert cria ou substitui por (tenant, número). Se a guardada estiver
	// travada, não altera nada e devolve ErrRemessaTravada — atômico no banco.
	Upsert(ctx context.Context, r *Remessa) (*Remessa, error)
	// MudarStatus aplica a transição de forma atômica. ErrTransicaoInvalida se
	// não vale; (nil, nil) se a remessa não existe.
	MudarStatus(ctx context.Context, input *MudarStatusRemessaInput) (*Remessa, error)
	List(ctx context.Context, filters *RemessaFilters) (*t.PaginatedResult[Remessa], error)
}
