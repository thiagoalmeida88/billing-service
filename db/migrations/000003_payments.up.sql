-- Pagamentos da spec 003. O cliente e a OS são os do orçamento e vêm por JOIN. O e-mail do
-- pagador não é gravado: só passa pela memória, a caminho do Mercado Pago (RNF-02).
CREATE TABLE payments (
    id                uuid        PRIMARY KEY,
    -- Um pagamento por orçamento (RN-02).
    budget_id         uuid        NOT NULL UNIQUE REFERENCES budgets (id),
    amount_cents      bigint      NOT NULL CHECK (amount_cents > 0),
    status            text        NOT NULL
        CHECK (status IN ('PENDING', 'APPROVED', 'FAILED', 'REFUND_PENDING', 'REFUNDED', 'REFUND_FAILED')),
    failure_reason    text        CHECK (failure_reason IN ('EXPIRED', 'CANCELED')),
    -- ID da order no Mercado Pago. Vazio enquanto a cobrança não existir.
    charge_id         text        UNIQUE CHECK (length(charge_id) > 0),
    -- Entra na chave de idempotência da criação; só avança quando a tentativa anterior com
    -- certeza não vale mais.
    charge_attempt    integer     NOT NULL DEFAULT 1 CHECK (charge_attempt > 0),
    qr_code           text,
    qr_code_base64    text,
    ticket_url        text,
    expires_at        timestamptz,
    refund_attempts   integer     NOT NULL DEFAULT 0 CHECK (refund_attempts >= 0),
    -- Agenda da conferência no Mercado Pago. Vazia quando não há o que esperar.
    next_check_at     timestamptz,
    -- Quando a OS foi cancelada com o pagamento em andamento.
    undo_requested_at timestamptz,
    created_at        timestamptz NOT NULL,
    approved_at       timestamptz,
    failed_at         timestamptz,
    refunded_at       timestamptz,
    -- Lock otimista: toda atualização confere a versão lida e soma 1.
    version           integer     NOT NULL DEFAULT 1 CHECK (version > 0),

    CONSTRAINT payments_charge_has_expiry_check CHECK ((charge_id IS NULL) = (expires_at IS NULL)),
    -- Sem cobrança, o pagamento só pode aguardar ou falhar.
    CONSTRAINT payments_money_needs_charge_check
        CHECK (charge_id IS NOT NULL OR status IN ('PENDING', 'FAILED')),
    -- A falha fica no histórico: um pagamento que falhou ainda pode ser pago e estornado (RN-05).
    CONSTRAINT payments_failure_has_reason_check CHECK ((failed_at IS NULL) = (failure_reason IS NULL)),
    CONSTRAINT payments_failed_has_date_check CHECK (status <> 'FAILED' OR failed_at IS NOT NULL),
    CONSTRAINT payments_paid_has_date_check
        CHECK (status IN ('PENDING', 'FAILED') OR approved_at IS NOT NULL),
    CONSTRAINT payments_refunded_has_date_check CHECK ((status = 'REFUNDED') = (refunded_at IS NOT NULL))
);

-- A rotina procura só os pagamentos agendados, que são poucos.
CREATE INDEX payments_next_check_at_idx
    ON payments (next_check_at)
    WHERE next_check_at IS NOT NULL;
