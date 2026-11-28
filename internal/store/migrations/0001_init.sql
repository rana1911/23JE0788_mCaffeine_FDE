-- 0001_init: users, purchase orders, line items and the append-only action log.
--
-- Tables live in the private `app` schema, which Supabase's Data API
-- (PostgREST) does not expose. RLS is also enabled with no policies so that
-- even if the schema were exposed, the anon/authenticated roles see nothing.
-- The backend connects as the table owner, which bypasses RLS.
--
-- Money is BIGINT paise (1 INR = 100 paise). Never use floats for money.

CREATE SCHEMA IF NOT EXISTS app;

-- updated_at maintenance -------------------------------------------------------

CREATE FUNCTION app.set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;

-- users -----------------------------------------------------------------------

CREATE TABLE app.users (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    username      text        NOT NULL,
    display_name  text        NOT NULL,
    password_hash text        NOT NULL,
    roles         text[]      NOT NULL,
    is_active     boolean     NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT users_username_key    UNIQUE (username),
    CONSTRAINT users_username_format CHECK (username ~ '^[a-z0-9_]{3,32}$'),
    CONSTRAINT users_roles_valid     CHECK (
        cardinality(roles) > 0
        AND roles <@ ARRAY['creator', 'approver']::text[]
    ),
    CONSTRAINT users_password_bcrypt CHECK (password_hash LIKE '$2%')
);

CREATE TRIGGER users_set_updated_at
    BEFORE UPDATE ON app.users
    FOR EACH ROW EXECUTE FUNCTION app.set_updated_at();

-- purchase_orders ---------------------------------------------------------------

CREATE TABLE app.purchase_orders (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- NULL while a freshly uploaded draft has no PO number yet; required to submit.
    po_number            text,
    vendor_name          text        NOT NULL DEFAULT '',
    vendor_address       text        NOT NULL DEFAULT '',
    vendor_gstin         text        NOT NULL DEFAULT '',
    po_date              date,
    delivery_date        date,
    currency             text        NOT NULL DEFAULT 'INR',
    -- The total printed on the PO document. Whether it matches the sum of the
    -- line amounts (within Rs 1) is checked in Go on validate and submit: a
    -- CHECK constraint cannot sum child rows.
    document_total_paise bigint      NOT NULL DEFAULT 0,

    status               text        NOT NULL DEFAULT 'DRAFT',
    created_by           uuid        NOT NULL REFERENCES app.users (id),
    submitted_at         timestamptz,
    -- Any approver may review any SUBMITTED PO; there is no assignment.
    -- These three describe the current review decision only: set while
    -- APPROVED/REJECTED, and cleared on resubmission. The permanent record of
    -- every decision (including each rejection reason) is po_actions.
    reviewed_by          uuid                 REFERENCES app.users (id),
    reviewed_at          timestamptz,
    review_comment       text,

    -- Source PDF in private Supabase Storage, plus extraction output.
    pdf_storage_key      text,
    pdf_filename         text,
    pdf_size_bytes       bigint,
    pdf_sha256           text,
    extracted_text       text,
    extraction           jsonb,
    extraction_status    text,

    -- Optimistic concurrency: every update must match and bump this.
    version              integer     NOT NULL DEFAULT 1,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT purchase_orders_po_number_key UNIQUE (po_number),
    CONSTRAINT po_number_not_blank   CHECK (po_number IS NULL OR btrim(po_number) <> ''),
    CONSTRAINT po_status_valid       CHECK (status IN ('DRAFT', 'SUBMITTED', 'APPROVED', 'REJECTED')),
    CONSTRAINT po_currency_format    CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT po_total_nonneg       CHECK (document_total_paise >= 0),
    CONSTRAINT po_dates_ordered      CHECK (delivery_date IS NULL OR po_date IS NULL OR delivery_date >= po_date),
    -- A user with both roles (e.g. lead1) must never review their own PO.
    CONSTRAINT po_no_self_review     CHECK (reviewed_by IS NULL OR reviewed_by <> created_by),
    CONSTRAINT po_extraction_status  CHECK (extraction_status IS NULL OR extraction_status IN ('ok', 'partial', 'empty', 'failed')),
    CONSTRAINT po_pdf_size_positive  CHECK (pdf_size_bytes IS NULL OR pdf_size_bytes > 0),
    CONSTRAINT po_version_positive   CHECK (version > 0),
    -- Last line of defence behind the Go submit checks: a PO in the review
    -- queue or approved must have its header fields. REJECTED is excluded
    -- because its creator edits it (possibly through incomplete states)
    -- before resubmitting, which re-applies this check.
    CONSTRAINT po_submitted_complete CHECK (
        status NOT IN ('SUBMITTED', 'APPROVED') OR (
            po_number IS NOT NULL
            AND po_date IS NOT NULL
            AND btrim(vendor_name) <> ''
            AND submitted_at IS NOT NULL
            AND pdf_storage_key IS NOT NULL
        )
    ),
    -- Review fields are present exactly when a decision stands. Resubmitting
    -- (REJECTED -> SUBMITTED) must clear them or the UPDATE fails.
    CONSTRAINT po_review_matches_status CHECK (
        CASE
            WHEN status IN ('APPROVED', 'REJECTED') THEN reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL
            ELSE reviewed_by IS NULL AND reviewed_at IS NULL AND review_comment IS NULL
        END
    ),
    CONSTRAINT po_rejected_has_reason CHECK (status <> 'REJECTED' OR btrim(coalesce(review_comment, '')) <> '')
);

CREATE INDEX purchase_orders_created_by_idx ON app.purchase_orders (created_by, created_at DESC);
-- Review queue: every SUBMITTED PO, oldest first.
CREATE INDEX purchase_orders_status_idx     ON app.purchase_orders (status, submitted_at);

CREATE TRIGGER purchase_orders_set_updated_at
    BEFORE UPDATE ON app.purchase_orders
    FOR EACH ROW EXECUTE FUNCTION app.set_updated_at();

-- po_line_items -----------------------------------------------------------------

CREATE TABLE app.po_line_items (
    id               uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    po_id            uuid          NOT NULL REFERENCES app.purchase_orders (id) ON DELETE CASCADE,
    line_no          integer       NOT NULL,
    description      text          NOT NULL,
    -- Quantity is not money and may be fractional (e.g. 2.5 kg).
    quantity         numeric(14,3) NOT NULL,
    unit_price_paise bigint        NOT NULL,
    amount_paise     bigint        NOT NULL,

    CONSTRAINT po_line_items_po_line_key UNIQUE (po_id, line_no),
    CONSTRAINT line_no_positive          CHECK (line_no > 0),
    CONSTRAINT line_description_present  CHECK (btrim(description) <> ''),
    CONSTRAINT line_quantity_positive    CHECK (quantity > 0),
    CONSTRAINT line_amounts_nonneg       CHECK (unit_price_paise >= 0 AND amount_paise >= 0)
);

-- po_actions (append-only audit log) ---------------------------------------------

CREATE TABLE app.po_actions (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- RESTRICT: a PO with history cannot be deleted, so the log never dangles.
    po_id       uuid        NOT NULL REFERENCES app.purchase_orders (id) ON DELETE RESTRICT,
    actor_id    uuid        NOT NULL REFERENCES app.users (id) ON DELETE RESTRICT,
    action      text        NOT NULL,
    from_status text,
    to_status   text,
    comment     text,
    created_at  timestamptz NOT NULL DEFAULT now(),

    -- No REOPENED: a REJECTED PO is edited in place and resubmitted.
    CONSTRAINT po_actions_action_valid CHECK (action IN (
        'CREATED', 'UPDATED', 'DOCUMENT_REPLACED', 'SUBMITTED', 'APPROVED', 'REJECTED'
    )),
    CONSTRAINT po_actions_from_status_valid CHECK (from_status IS NULL OR from_status IN ('DRAFT', 'SUBMITTED', 'APPROVED', 'REJECTED')),
    CONSTRAINT po_actions_to_status_valid   CHECK (to_status   IS NULL OR to_status   IN ('DRAFT', 'SUBMITTED', 'APPROVED', 'REJECTED')),
    -- The durable copy of every rejection reason; survives resubmission.
    CONSTRAINT po_actions_rejection_reason  CHECK (action <> 'REJECTED' OR btrim(coalesce(comment, '')) <> '')
);

CREATE INDEX po_actions_po_idx ON app.po_actions (po_id, id);

CREATE FUNCTION app.reject_po_actions_mutation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'po_actions is append-only: % is not permitted', TG_OP
        USING ERRCODE = 'raise_exception',
              HINT = 'Record a new action instead of changing history.';
END;
$$;

CREATE TRIGGER po_actions_no_update_delete
    BEFORE UPDATE OR DELETE ON app.po_actions
    FOR EACH ROW EXECUTE FUNCTION app.reject_po_actions_mutation();

CREATE TRIGGER po_actions_no_truncate
    BEFORE TRUNCATE ON app.po_actions
    FOR EACH STATEMENT EXECUTE FUNCTION app.reject_po_actions_mutation();

-- Lock down access ------------------------------------------------------------------

ALTER TABLE app.users           ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.purchase_orders ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.po_line_items   ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.po_actions      ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON SCHEMA app FROM PUBLIC;

-- Supabase-specific API roles; skipped on plain Postgres (local dev, tests).
DO $$
DECLARE r text;
BEGIN
    FOREACH r IN ARRAY ARRAY['anon', 'authenticated'] LOOP
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r) THEN
            EXECUTE format('REVOKE ALL ON SCHEMA app FROM %I', r);
            EXECUTE format('REVOKE ALL ON ALL TABLES IN SCHEMA app FROM %I', r);
            EXECUTE format('REVOKE ALL ON ALL SEQUENCES IN SCHEMA app FROM %I', r);
            EXECUTE format('REVOKE ALL ON ALL FUNCTIONS IN SCHEMA app FROM %I', r);
        END IF;
    END LOOP;
END;
$$;
