-- Orçamentos da spec 002. Cada revisão da OS é um orçamento com ID próprio; a mais nova
-- substitui a anterior, que fica no histórico com superseded_at preenchido.
CREATE TABLE budgets (
    id               uuid        PRIMARY KEY,
    -- IDs de outros serviços: o catálogo do grupo não fixa o formato, então são texto.
    service_order_id text        NOT NULL CHECK (service_order_id ~ '^[A-Za-z0-9._-]{1,64}$'),
    customer_id      text        NOT NULL CHECK (customer_id ~ '^[A-Za-z0-9._-]{1,64}$'),
    revision         integer     NOT NULL CHECK (revision > 0),
    -- EXPIRED só passa a ser gravado na spec de eventos; até lá, a expiração é calculada.
    status           text        NOT NULL
        CHECK (status IN ('PENDING_APPROVAL', 'APPROVED', 'REJECTED', 'EXPIRED', 'CANCELED')),
    total_cents      bigint      NOT NULL CHECK (total_cents > 0),
    rejection_reason text
        CHECK (rejection_reason IN ('PRICE_TOO_HIGH', 'NOT_NOW', 'ELSEWHERE', 'OTHER')),
    created_at       timestamptz NOT NULL,
    valid_until      timestamptz NOT NULL,
    approved_at      timestamptz,
    rejected_at      timestamptz,
    canceled_at      timestamptz,
    superseded_at    timestamptz,
    -- Lock otimista: toda atualização confere a versão lida e soma 1.
    version          integer     NOT NULL DEFAULT 1 CHECK (version > 0),

    CONSTRAINT budgets_service_order_revision_key UNIQUE (service_order_id, revision),
    CONSTRAINT budgets_validity_check CHECK (valid_until > created_at),
    -- Só o recusado tem motivo. Um recusado não é cancelado depois: fica no histórico (RF-07).
    CONSTRAINT budgets_rejected_has_reason_check CHECK ((status = 'REJECTED') = (rejection_reason IS NOT NULL)),
    CONSTRAINT budgets_rejected_has_date_check CHECK ((status = 'REJECTED') = (rejected_at IS NOT NULL)),
    CONSTRAINT budgets_approved_has_date_check CHECK (status <> 'APPROVED' OR approved_at IS NOT NULL),
    CONSTRAINT budgets_canceled_has_date_check CHECK ((status = 'CANCELED') = (canceled_at IS NOT NULL))
);

-- No máximo um orçamento valendo por OS: o que não foi substituído (RN-03).
CREATE UNIQUE INDEX budgets_one_current_per_service_order
    ON budgets (service_order_id)
    WHERE superseded_at IS NULL;

CREATE TABLE budget_items (
    budget_id        uuid     NOT NULL REFERENCES budgets (id) ON DELETE CASCADE,
    -- A ordem em que os itens chegaram da OS.
    position         smallint NOT NULL CHECK (position >= 0),
    type             text     NOT NULL CHECK (type IN ('SERVICE', 'PART')),
    reference_id     text     NOT NULL CHECK (reference_id ~ '^[A-Za-z0-9._-]{1,64}$'),
    description      text     NOT NULL CHECK (char_length(description) BETWEEN 1 AND 200),
    quantity         integer  NOT NULL CHECK (quantity BETWEEN 1 AND 9999),
    unit_price_cents bigint   NOT NULL CHECK (unit_price_cents >= 0),

    PRIMARY KEY (budget_id, position)
);

-- Cancelamentos de OS, inclusive os que chegam antes do orçamento: com a OS aqui, o
-- orçamento dela não é mais criado (RF-07).
CREATE TABLE canceled_service_orders (
    service_order_id text        PRIMARY KEY CHECK (service_order_id ~ '^[A-Za-z0-9._-]{1,64}$'),
    canceled_at      timestamptz NOT NULL
);
