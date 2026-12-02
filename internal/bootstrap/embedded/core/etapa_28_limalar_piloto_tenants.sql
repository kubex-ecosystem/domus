-- ============================================================================
-- ETAPA 28: Limalar — tenants do piloto
-- ============================================================================
-- Cria a org Limalar e os três tenants do piloto (um por corretor), para que a
-- operação real tenha onde pousar. É dado de referência, não schema.
--
-- SEM DADO PESSOAL. Nenhum usuário, nenhum e-mail, nenhum nome de pessoa e
-- nenhum tenant_membership nascem aqui. Os vínculos entre corretor e tenant
-- são feitos fora do repositório (operação, Task 8 do plano limalar-base),
-- porque identidade de pessoa real não se versiona em seed.
--
-- CONFINAMENTO. Tudo pertence à org '52000000-0000-0000-0000-000000000000'.
-- Como o gateway resolve tenant por membership, sem vínculo ninguém enxerga
-- estes tenants — inclusive numa instalação de produção.
--
-- REMOÇÃO. Dois comandos (tenant antes da org, por causa da FK), supondo que
-- nada mais tenha sido criado sob eles:
--
--   DELETE FROM tenant WHERE org_id = '52000000-0000-0000-0000-000000000000';
--   DELETE FROM org    WHERE id     = '52000000-0000-0000-0000-000000000000';
--
-- IDEMPOTÊNCIA. Ids fixos e todo INSERT termina em ON CONFLICT DO NOTHING —
-- sem arbiter, para cobrir também a unicidade de slug e domain. Reexecutar não
-- duplica nem sobrescreve nada.
--
-- Depende de: etapa_1 (tabelas org e tenant)
-- ============================================================================
SET search_path TO public;
\echo 'ETAPA 28: Criando org e tenants do piloto Limalar...'

INSERT INTO org (id, name)
VALUES ('52000000-0000-0000-0000-000000000000', 'Limalar')
ON CONFLICT DO NOTHING;

INSERT INTO tenant (id, org_id, name, slug, plan, is_active)
VALUES
    ('52000000-0000-0000-0000-000000000001', '52000000-0000-0000-0000-000000000000', 'Limalar · Piloto 01', 'limalar-piloto-01', 'piloto', true),
    ('52000000-0000-0000-0000-000000000002', '52000000-0000-0000-0000-000000000000', 'Limalar · Piloto 02', 'limalar-piloto-02', 'piloto', true),
    ('52000000-0000-0000-0000-000000000003', '52000000-0000-0000-0000-000000000000', 'Limalar · Piloto 03', 'limalar-piloto-03', 'piloto', true)
ON CONFLICT DO NOTHING;
\echo '  Org e tenants do piloto criados (sem usuários nem vínculos)'
