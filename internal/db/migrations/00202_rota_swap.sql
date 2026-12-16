-- +goose Up
-- Staff requests, the second batch's second half (docs/STAFF_REQUEST_DESIGN.md
-- §6.7–§6.9): swapping, giving away and picking up shifts (HB-), overtime
-- (JB-) and time off for it, and the attendance marked late, early or
-- absent against the rota. Nothing here is money: overtime paid is only
-- listed (the monthly sheet, the third batch), time off is in hours.

-- a swap, a shift given to someone, waits for that person first (peer); one
-- nobody answered in a day lapses (expired)
ALTER TABLE staff_requests DROP CONSTRAINT staff_requests_kind_check;
ALTER TABLE staff_requests ADD CONSTRAINT staff_requests_kind_check
    CHECK (kind IN ('leave', 'punch', 'other', 'swap', 'overtime'));
ALTER TABLE staff_requests DROP CONSTRAINT staff_requests_status_check;
ALTER TABLE staff_requests ADD CONSTRAINT staff_requests_status_check
    CHECK (status IN ('peer', 'pending', 'returned', 'approved', 'rejected', 'withdrawn', 'revoked', 'expired'));
CREATE INDEX staff_requests_peer ON staff_requests (submitted_at) WHERE status = 'peer';

-- the colleague said yes or no; a swap within the post went through by
-- itself (auto); nobody answered (expire); another took the open shift
ALTER TABLE staff_request_steps DROP CONSTRAINT staff_request_steps_action_check;
ALTER TABLE staff_request_steps ADD CONSTRAINT staff_request_steps_action_check
    CHECK (action IN ('submit', 'resubmit', 'filed', 'approve', 'reject', 'return', 'forward', 'comment', 'withdraw',
        'revoke_ask', 'revoke', 'revoke_no', 'file', 'peer_yes', 'peer_no', 'auto', 'expire', 'taken'));

-- a shift added for overtime; an open shift told to the post once
ALTER TABLE rota_shifts DROP CONSTRAINT rota_shifts_source_check;
ALTER TABLE rota_shifts ADD CONSTRAINT rota_shifts_source_check
    CHECK (source IN ('template', 'copy', 'manual', 'leave', 'swap', 'pickup', 'overtime'));
ALTER TABLE rota_shifts ADD COLUMN announced_at TIMESTAMPTZ;

-- minutes late or early that are not marked (§6.9)
ALTER TABLE rota_settings ADD COLUMN grace_min INT NOT NULL DEFAULT 5 CHECK (grace_min BETWEEN 0 AND 60);

-- +goose Down
-- Time off given for overtime is in the leave ledger, which is only added
-- to: once there is any, this cannot be undone (review 5b80f72 M3-7).
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM leave_ledger l JOIN staff_requests r ON r.id = l.request_id WHERE r.kind IN ('swap', 'overtime')) THEN
        RAISE EXCEPTION '00202 cannot be undone: overtime was given as time off; restore the backup taken before upgrading';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE rota_settings DROP COLUMN grace_min;
ALTER TABLE rota_shifts DROP COLUMN announced_at;
DELETE FROM rota_shifts WHERE source = 'overtime';
ALTER TABLE rota_shifts DROP CONSTRAINT rota_shifts_source_check;
ALTER TABLE rota_shifts ADD CONSTRAINT rota_shifts_source_check
    CHECK (source IN ('template', 'copy', 'manual', 'leave', 'swap', 'pickup'));
DELETE FROM staff_request_steps WHERE action IN ('peer_yes', 'peer_no', 'auto', 'expire', 'taken');
ALTER TABLE staff_request_steps DROP CONSTRAINT staff_request_steps_action_check;
ALTER TABLE staff_request_steps ADD CONSTRAINT staff_request_steps_action_check
    CHECK (action IN ('submit', 'resubmit', 'filed', 'approve', 'reject', 'return', 'forward', 'comment', 'withdraw',
        'revoke_ask', 'revoke', 'revoke_no', 'file'));
DROP INDEX staff_requests_peer;
DELETE FROM staff_requests WHERE kind IN ('swap', 'overtime') OR status IN ('peer', 'expired');
ALTER TABLE staff_requests DROP CONSTRAINT staff_requests_status_check;
ALTER TABLE staff_requests ADD CONSTRAINT staff_requests_status_check
    CHECK (status IN ('pending', 'returned', 'approved', 'rejected', 'withdrawn', 'revoked'));
ALTER TABLE staff_requests DROP CONSTRAINT staff_requests_kind_check;
ALTER TABLE staff_requests ADD CONSTRAINT staff_requests_kind_check CHECK (kind IN ('leave', 'punch', 'other'));
