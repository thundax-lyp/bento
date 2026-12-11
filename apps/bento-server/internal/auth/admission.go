package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/lib/pq"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

var ErrRestoreConflict = errors.New("member exit cannot be restored")

var errAdmissionConflict = errors.New("member identity binding conflict")
var errAdmissionSession = errors.New("operator session expired or revoked")

func (a *Auth) RegisterAdmission(mux *http.ServeMux, roles RoleReader, requireOperator func(context.Context, *sql.Tx, string) error, restore func(context.Context, *sql.Tx, Session, string, string, string) error) {
	handler := http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, ok := a.FromRequest(r)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !roles.Operator(r.Context(), actor.MemberID) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		exitID := r.PathValue("exitId")
		var input struct {
			Identity
			Reason string
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF ||
			input.Issuer != a.issuer || strings.TrimSpace(input.Subject) == "" || len(input.Subject) > 255 ||
			strings.TrimSpace(input.Reason) == "" || len(input.Reason) > 1024 ||
			strings.ContainsRune(input.Subject+input.Reason, 0) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), a.Timeouts.Get(config.AuthQuery))
		defer cancel()
		reason := strings.TrimSpace(input.Reason)
		var member string
		var err error
		if exitID == "" {
			member, err = a.admit(ctx, actor, input.Identity, reason, requireOperator)
		} else {
			member, err = a.restore(ctx, actor, input.Identity, exitID, reason, requireOperator, restore)
		}
		switch {
		case errors.Is(err, ErrRoleForbidden):
			w.WriteHeader(http.StatusForbidden)
		case errors.Is(err, errAdmissionSession):
			w.WriteHeader(http.StatusUnauthorized)
		case errors.Is(err, ErrMemberRevoked), errors.Is(err, errAdmissionConflict), errors.Is(err, ErrRestoreConflict):
			w.WriteHeader(http.StatusConflict)
		case err != nil:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(struct {
				MemberID string `json:"memberId"`
				Issuer   string `json:"issuer"`
				Subject  string `json:"subject"`
				State    string `json:"memberState"`
			}{member, input.Issuer, input.Subject, "active"})
		}
	}))
	mux.Handle("POST /api/v1/ops/members", handler)
	if restore != nil {
		mux.Handle("POST /api/v1/ops/member-exits/{exitId}/restore", handler)
	}
}

func (a *Auth) admit(ctx context.Context, actor Session, identity Identity, reason string, requireOperator func(context.Context, *sql.Tx, string) error) (string, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	member, _, err := lookupMemberBinding(ctx, tx, identity)
	if err != nil {
		return "", err
	}
	if member == "" {
		if a.members[identity] != "" {
			return "", errAdmissionConflict
		}
		member = "member-" + sessionID(identity.Issuer+"\x00"+identity.Subject)
		for _, id := range a.members {
			if id == member {
				return "", errAdmissionConflict
			}
		}
	}

	if err := lockOperatorAndMember(ctx, tx, actor, member); err != nil {
		return "", err
	}
	if err := requireOperator(ctx, tx, actor.MemberID); err != nil {
		return "", err
	}
	if err := RequireActiveMember(ctx, tx, member); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO bento_member_admissions (issuer, subject, member_id, reason, actor_id)
 VALUES ($1, $2, $3, $4, $5)
 ON CONFLICT (issuer, subject) DO UPDATE
 SET directory_only = false, reason = EXCLUDED.reason, actor_id = EXCLUDED.actor_id,
 admitted_at = clock_timestamp()
 WHERE bento_member_admissions.directory_only AND bento_member_admissions.member_id = EXCLUDED.member_id`, identity.Issuer, identity.Subject, member, reason, actor.MemberID); err != nil {
		var pgErr *pq.Error
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return "", errAdmissionConflict
		}
		return "", err
	}
	var stored string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(
 (SELECT member_id FROM bento_member_admissions WHERE issuer = $1 AND subject = $2), '')`,
		identity.Issuer, identity.Subject).Scan(&stored)
	if err != nil {
		return "", err
	}
	if stored != member {
		return "", errAdmissionConflict
	}
	return member, tx.Commit()
}

func lockOperatorAndMember(ctx context.Context, tx *sql.Tx, actor Session, member string) error {
	// Use the same lock order as exit, including when an operator admits themself.
	first, second := actor.MemberID, member
	if first > second {
		first, second = second, first
	}
	if err := LockMember(ctx, tx, first); err != nil {
		return err
	}
	if first != second {
		if err := LockMember(ctx, tx, second); err != nil {
			return err
		}
	}
	var authorized bool
	err := tx.QueryRowContext(ctx, `SELECT true FROM bento_login_sessions s
 WHERE s.session_id = $1 AND s.member_id = $2 AND s.expires_at > clock_timestamp()
 AND NOT EXISTS (SELECT 1 FROM bento_member_revocations WHERE member_id = s.member_id)
 FOR SHARE`, actor.SessionID, actor.MemberID).Scan(&authorized)
	if errors.Is(err, sql.ErrNoRows) {
		return errAdmissionSession
	}
	if err != nil {
		return err
	}
	return nil
}

func (a *Auth) restore(ctx context.Context, actor Session, identity Identity, exitID, reason string,
	requireOperator func(context.Context, *sql.Tx, string) error,
	restore func(context.Context, *sql.Tx, Session, string, string, string) error) (string, error) {
	if len(exitID) > 255 || strings.ContainsRune(exitID, 0) {
		return "", ErrRestoreConflict
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	member, _, err := lookupMemberBinding(ctx, tx, identity)
	if err != nil {
		return "", err
	}
	if member == "" {
		return "", ErrRestoreConflict
	}
	if err := lockOperatorAndMember(ctx, tx, actor, member); err != nil {
		return "", err
	}
	if err := requireOperator(ctx, tx, actor.MemberID); err != nil {
		return "", err
	}
	if err := restore(ctx, tx, actor, member, exitID, reason); err != nil {
		return "", err
	}
	// The operator's approval is durable even for a former directory-only member.
	if _, err := tx.ExecContext(ctx, `UPDATE bento_member_admissions SET directory_only = false
 WHERE member_id = $1 AND directory_only`, member); err != nil {
		return "", err
	}
	return member, tx.Commit()
}
