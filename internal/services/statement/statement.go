package statement

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
	"time"
)

type Line struct {
	Date              string
	Reference         string
	Type              string
	Description       string
	Source            string
	Destination       string
	AmountKobo        int64
	Currency          string
	Status            string
	ProviderReference string
}

type StatementData struct {
	Title       string
	AccountName string
	PeriodLabel string
	GeneratedAt time.Time
	Currency    string
	Lines       []Line
}

func FormatMoney(kobo int64, currency string) string {
	if currency == "" {
		currency = "NGN"
	}
	neg := kobo < 0
	if neg {
		kobo = -kobo
	}
	major := kobo / 100
	minor := kobo % 100
	if neg {
		return fmt.Sprintf("-%s %d.%02d", currency, major, minor)
	}
	return fmt.Sprintf("%s %d.%02d", currency, major, minor)
}

func ReconcileTotals(lines []Line) (salaryInKobo, allocationsOutKobo, transfersOutKobo, returnsInKobo, netKobo int64) {
	for _, l := range lines {
		if l.Status != "successful" && l.Status != "completed" {
			continue
		}
		switch l.Type {
		case "salary_receipt":
			salaryInKobo += l.AmountKobo
		case "wallet_allocation":
			allocationsOutKobo += l.AmountKobo
		case "beneficiary_transfer":
			transfersOutKobo += l.AmountKobo
		case "wallet_return":
			returnsInKobo += l.AmountKobo
		}
	}
	netKobo = salaryInKobo + returnsInKobo - allocationsOutKobo - transfersOutKobo
	return
}

// GenerateCSV produces a reconciled CSV account statement (FR-22 / FR-23).
func GenerateCSV(data StatementData) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)

	currency := data.Currency
	if currency == "" {
		currency = "NGN"
	}

	_ = w.Write([]string{"PaySplit Account Statement"})
	_ = w.Write([]string{"Account", csvSafe(data.AccountName)})
	_ = w.Write([]string{"Period", csvSafe(data.PeriodLabel)})
	_ = w.Write([]string{"Generated At", data.GeneratedAt.UTC().Format(time.RFC3339)})
	_ = w.Write([]string{"Currency", currency})
	_ = w.Write([]string{})

	_ = w.Write([]string{
		"Date", "Reference", "Type", "Description", "Source",
		"Destination", "Amount (Minor Units)", "Amount", "Status", "Provider Reference",
	})

	for _, l := range data.Lines {
		_ = w.Write([]string{
			csvSafe(l.Date),
			csvSafe(l.Reference),
			csvSafe(l.Type),
			csvSafe(l.Description),
			csvSafe(l.Source),
			csvSafe(l.Destination),
			fmt.Sprintf("%d", l.AmountKobo),
			FormatMoney(l.AmountKobo, l.Currency),
			csvSafe(l.Status),
			csvSafe(l.ProviderReference),
		})
	}

	salIn, allocOut, xferOut, retIn, net := ReconcileTotals(data.Lines)
	_ = w.Write([]string{})
	_ = w.Write([]string{"Reconciliation Summary"})
	_ = w.Write([]string{"Confirmed Salary Received", fmt.Sprintf("%d", salIn), FormatMoney(salIn, currency)})
	_ = w.Write([]string{"Successful Wallet Allocations", fmt.Sprintf("%d", allocOut), FormatMoney(allocOut, currency)})
	_ = w.Write([]string{"Successful Beneficiary Transfers", fmt.Sprintf("%d", xferOut), FormatMoney(xferOut, currency)})
	_ = w.Write([]string{"Successful Wallet Returns", fmt.Sprintf("%d", retIn), FormatMoney(retIn, currency)})
	_ = w.Write([]string{"Net Remaining (Confirmed)", fmt.Sprintf("%d", net), FormatMoney(net, currency)})

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// csvSafe neutralizes spreadsheet formula injection characters.
func csvSafe(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// GeneratePDF produces a valid, standards-compliant PDF 1.4 statement with zero external dependencies (FR-22 / FR-23).
func GeneratePDF(data StatementData) []byte {
	currency := data.Currency
	if currency == "" {
		currency = "NGN"
	}

	lines := make([]string, 0, len(data.Lines)+20)
	title := data.Title
	if title == "" {
		title = "PaySplit Account Statement"
	}
	lines = append(lines, title)
	lines = append(lines, "Account: "+data.AccountName)
	lines = append(lines, "Period: "+data.PeriodLabel)
	lines = append(lines, "Generated: "+data.GeneratedAt.UTC().Format(time.RFC3339)+" | Currency: "+currency)
	lines = append(lines, strings.Repeat("-", 92))
	lines = append(lines, fmt.Sprintf("%-10s  %-22s  %-16s  %-15s  %-12s", "DATE", "REFERENCE", "TYPE", "AMOUNT", "STATUS"))
	lines = append(lines, strings.Repeat("-", 92))

	if len(data.Lines) == 0 {
		lines = append(lines, "No transactions recorded for the selected period.")
	} else {
		for _, l := range data.Lines {
			d := truncate(l.Date, 10)
			ref := truncate(l.Reference, 22)
			typ := truncate(l.Type, 16)
			amt := truncate(FormatMoney(l.AmountKobo, l.Currency), 15)
			st := truncate(l.Status, 12)
			lines = append(lines, fmt.Sprintf("%-10s  %-22s  %-16s  %-15s  %-12s", d, ref, typ, amt, st))
		}
	}

	salIn, allocOut, xferOut, retIn, net := ReconcileTotals(data.Lines)
	lines = append(lines, strings.Repeat("-", 92))
	lines = append(lines, "RECONCILIATION SUMMARY (Confirmed/Successful Only)")
	lines = append(lines, fmt.Sprintf("  Confirmed Salary Received:       %s", FormatMoney(salIn, currency)))
	lines = append(lines, fmt.Sprintf("  Successful Wallet Allocations:   %s", FormatMoney(allocOut, currency)))
	lines = append(lines, fmt.Sprintf("  Successful Beneficiary Payouts:  %s", FormatMoney(xferOut, currency)))
	lines = append(lines, fmt.Sprintf("  Successful Wallet Returns:       %s", FormatMoney(retIn, currency)))
	lines = append(lines, fmt.Sprintf("  Net Remaining (Confirmed):       %s", FormatMoney(net, currency)))

	return renderPDFPages(lines)
}

func truncate(s string, max int) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
	if len(s) <= max {
		return s
	}
	if max <= 3 {
		return s[:max]
	}
	return s[:max-3] + "..."
}

func escapePDFText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch < 32 || ch > 126 {
			ch = ' '
		}
		switch ch {
		case '\\', '(', ')':
			b.WriteByte('\\')
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func renderPDFPages(allLines []string) []byte {
	const linesPerPage = 52
	pageChunks := make([][]string, 0, (len(allLines)/linesPerPage)+1)
	for i := 0; i < len(allLines); i += linesPerPage {
		end := i + linesPerPage
		if end > len(allLines) {
			end = len(allLines)
		}
		pageChunks = append(pageChunks, allLines[i:end])
	}
	if len(pageChunks) == 0 {
		pageChunks = append(pageChunks, []string{"PaySplit Statement"})
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")

	// Object IDs:
	// 1 = Catalog, 2 = Pages, 3 = Font (Courier), then pairs (Page, Content)
	offsets := make([]int, 1) // index 0 unused

	writeObj := func(body string) int {
		id := len(offsets)
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
		return id
	}

	// Reserve 1, 2, 3
	offsets = append(offsets, 0, 0, 0)

	kids := make([]string, 0, len(pageChunks))
	pageObjIDs := make([]int, 0, len(pageChunks))

	for idx, chunk := range pageChunks {
		var content bytes.Buffer
		content.WriteString("BT\n/F1 8.5 Tf\n40 755 Td\n13 TL\n")
		for _, line := range chunk {
			fmt.Fprintf(&content, "(%s) Tj T*\n", escapePDFText(line))
		}
		fmt.Fprintf(&content, "() Tj T*\n(Page %d of %d - Generated by PaySplit Backend) Tj\nET\n", idx+1, len(pageChunks))

		stream := content.String()
		contentObjID := writeObj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream))
		pageObjID := writeObj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentObjID))
		pageObjIDs = append(pageObjIDs, pageObjID)
		kids = append(kids, fmt.Sprintf("%d 0 R", pageObjID))
	}

	// Patch reserved objects 1, 2, 3
	offsets[1] = buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	offsets[2] = buf.Len()
	fmt.Fprintf(&buf, "2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", strings.Join(kids, " "), len(pageObjIDs))

	offsets[3] = buf.Len()
	buf.WriteString("3 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>\nendobj\n")

	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(offsets))
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i < len(offsets); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xrefPos)
	return buf.Bytes()
}
