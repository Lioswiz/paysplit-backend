package database

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/jackc/pgx/v5/pgconn"
)

func DiagnosticError(err error) string {
	if err == nil {
		return "no error"
	}

	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "28P01":
			return "PostgreSQL authentication failed (28P01)"
		case "28000":
			return "PostgreSQL authorization rejected (28000)"
		case "3D000":
			return "PostgreSQL database does not exist (3D000)"
		case "53300":
			return "PostgreSQL connection limit exceeded (53300)"
		case "57P03":
			return "PostgreSQL database is unavailable (57P03)"
		default:
			return fmt.Sprintf(
				"PostgreSQL rejected connection (SQLSTATE: %s)",
				pgErr.Code,
			)
		}
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return "Database connection deadline exceeded"
	}

	var dnsErr *net.DNSError

	if errors.As(err, &dnsErr) {
		return "Database hostname resolution failed"
	}

	var netErr net.Error

	if errors.As(err, &netErr) && netErr.Timeout() {
		return "Database network connection timed out"
	}

	switch err.Error() {
	case "DATABASE_URL is missing":
		return "DATABASE_URL environment variable is missing"
	case "invalid database configuration":
		return "DATABASE_URL configuration is invalid"
	case "database initialization failed":
		return "Database pool initialization failed"
	}

	return fmt.Sprintf(
		"Database connection failed (error type: %T)",
		errors.Unwrap(err),
	)
}
