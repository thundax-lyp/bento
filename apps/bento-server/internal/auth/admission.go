package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/lib/pq"
)

var errAdmissionConflict = errors.New("member identity binding conflict")
var errAdmissionSession = errors.New("operator session expired or revoked")

func (a *Auth) RegisterAdmission(mux *http.ServeMux, operators map[string]bool) {
	operators = maps.Clone(operators)
	mux.Handle("POST /api/v1/ops/members", http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, ok := a.FromRequest(r)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !operators[actor.MemberID] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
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
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		member, err := a.admit(ctx, actor, input.Identity, strings.TrimSpace(input.Reason))
		switch {
		case errors.Is(err, errAdmissionSession):
			w.WriteHeader(http.StatusUnauthorized)
		case errors.Is(err, ErrMemberRevoked), errors.Is(err, errAdmissionConflict):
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
	})))
}

func (a *Auth) admit(ctx context.Context, actor Session, identity Identity, reason string) (string, error) {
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

	// Use the same lock order as exit, including when an operator admits themself.
	first, second := actor.MemberID, member
	if first > second {
		first, second = second, first
	}
	if err := LockMember(ctx, tx, first); err != nil {
		return "", err
	}
	if first != second {
		if err := LockMember(ctx, tx, second); err != nil {
			return "", err
		}
	}
	var authorized bool
	err = tx.QueryRowContext(ctx, `SELECT true FROM bento_login_sessions s
 WHERE s.session_id = $1 AND s.member_id = $2 AND s.expires_at > clock_timestamp()
 AND NOT EXISTS (SELECT 1 FROM bento_member_revocations WHERE member_id = s.member_id)
 FOR SHARE`, actor.SessionID, actor.MemberID).Scan(&authorized)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errAdmissionSession
	}
	if err != nil {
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
