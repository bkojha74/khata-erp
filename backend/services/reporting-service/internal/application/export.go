package application

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"

	"github.com/khata-erp/backend/services/reporting-service/internal/domain"
)

func escapePDFText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `(`, `\(`)
	s = strings.ReplaceAll(s, `)`, `\)`)
	return s
}

func buildEODPDF(snap domain.DailyEODSnapshot) ([]byte, error) {
	lines := []string{
		fmt.Sprintf("KHATA ERP - DAILY EOD REPORT (%s)", snap.BusinessDate),
		fmt.Sprintf("Tenant: %s | Branch: %s | Snapshot: %s", snap.TenantID, snap.BranchID, snap.SnapshotID),
		fmt.Sprintf("Invoices: %d | Gross: Rs %.2f | Returns: Rs %.2f | Net Sales: Rs %.2f",
			snap.SalesSummary.InvoiceCount,
			float64(snap.SalesSummary.GrossSalesPaise)/100.0,
			float64(snap.SalesSummary.ReturnsPaise)/100.0,
			float64(snap.SalesSummary.NetSalesPaise)/100.0),
		fmt.Sprintf("Tax Collected: Rs %.2f | Cash: Rs %.2f | Digital: Rs %.2f | Khata Credit: Rs %.2f",
			float64(snap.SalesSummary.TaxCollectedPaise)/100.0,
			float64(snap.SalesSummary.CashPaise)/100.0,
			float64(snap.SalesSummary.DigitalPaise)/100.0,
			float64(snap.SalesSummary.CreditToKhataPaise)/100.0),
		fmt.Sprintf("Profit: Taxable Rev Rs %.2f | COGS Rs %.2f | OpEx Rs %.2f | Net Profit Rs %.2f",
			float64(snap.ProfitSummary.NetTaxableRevenuePaise)/100.0,
			float64(snap.ProfitSummary.COGS_Paise)/100.0,
			float64(snap.ProfitSummary.OperatingExpensePaise)/100.0,
			float64(snap.ProfitSummary.NetProfitPaise)/100.0),
		fmt.Sprintf("Cash Reconciliation: Expected Rs %.2f | Counted Rs %.2f | Variance Rs %.2f",
			float64(snap.CashReconciliation.ExpectedCashPaise)/100.0,
			float64(snap.CashReconciliation.CountedCashPaise)/100.0,
			float64(snap.CashReconciliation.VariancePaise)/100.0),
		"------------------------------------------------------------------------",
		"SKU | Item Name | Open | In | Out | Close | Value (INR)",
	}
	for _, it := range snap.InventorySnapshot {
		lines = append(lines, fmt.Sprintf("%s | %s | %d | %d | %d | %d | %.2f",
			it.SKU, it.Name, it.OpeningMilli, it.PurchasedInMilli, it.SoldOutMilli, it.ClosingMilli, float64(it.ClosingValuePaise)/100.0))
	}

	var stream bytes.Buffer
	stream.WriteString("BT\n/F1 10 Tf\n40 760 Td\n14 TL\n")
	for _, ln := range lines {
		_, _ = fmt.Fprintf(&stream, "(%s) Tj T*\n", escapePDFText(ln))
	}
	stream.WriteString("ET\n")
	content := stream.String()

	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>\nendobj\n",
		"4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
		fmt.Sprintf("5 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(content), content),
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs)+1)
	for i, obj := range objs {
		offsets[i+1] = pdf.Len()
		pdf.WriteString(obj)
	}
	xrefOffset := pdf.Len()
	_, _ = fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for i := 1; i <= len(objs); i++ {
		_, _ = fmt.Fprintf(&pdf, "%010d 00000 n \n", offsets[i])
	}
	_, _ = fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefOffset)
	return pdf.Bytes(), nil
}

func escapeXML(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func xlsxCellRef(col, row int) string {
	colName := ""
	c := col
	for c > 0 {
		rem := (c - 1) % 26
		colName = string(rune('A'+rem)) + colName
		c = (c - 1) / 26
	}
	return fmt.Sprintf("%s%d", colName, row)
}

func buildWorksheetXML(rows [][]any) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for rIdx, row := range rows {
		rowNum := rIdx + 1
		_, _ = fmt.Fprintf(&b, `<row r="%d">`, rowNum)
		for cIdx, val := range row {
			ref := xlsxCellRef(cIdx+1, rowNum)
			switch v := val.(type) {
			case int:
				_, _ = fmt.Fprintf(&b, `<c r="%s"><v>%d</v></c>`, ref, v)
			case int64:
				_, _ = fmt.Fprintf(&b, `<c r="%s"><v>%d</v></c>`, ref, v)
			case float64:
				_, _ = fmt.Fprintf(&b, `<c r="%s"><v>%.2f</v></c>`, ref, v)
			default:
				_, _ = fmt.Fprintf(&b, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, escapeXML(csvSafe(fmt.Sprint(v))))
			}
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData></worksheet>`)
	return b.String()
}

func buildEODXLSX(snap domain.DailyEODSnapshot) ([]byte, error) {
	summaryRows := [][]any{
		{"Metric", "Value"},
		{"Business Date", snap.BusinessDate},
		{"Tenant ID", snap.TenantID},
		{"Branch ID", snap.BranchID},
		{"Invoice Count", snap.SalesSummary.InvoiceCount},
		{"Gross Sales (Paise)", snap.SalesSummary.GrossSalesPaise},
		{"Returns (Paise)", snap.SalesSummary.ReturnsPaise},
		{"Net Sales (Paise)", snap.SalesSummary.NetSalesPaise},
		{"Tax Collected (Paise)", snap.SalesSummary.TaxCollectedPaise},
		{"Net Taxable Revenue (Paise)", snap.ProfitSummary.NetTaxableRevenuePaise},
		{"COGS (Paise)", snap.ProfitSummary.COGS_Paise},
		{"Gross Profit (Paise)", snap.ProfitSummary.GrossProfitPaise},
		{"Operating Expense (Paise)", snap.ProfitSummary.OperatingExpensePaise},
		{"Net Profit (Paise)", snap.ProfitSummary.NetProfitPaise},
		{"Expected Cash (Paise)", snap.CashReconciliation.ExpectedCashPaise},
		{"Counted Cash (Paise)", snap.CashReconciliation.CountedCashPaise},
		{"Variance (Paise)", snap.CashReconciliation.VariancePaise},
	}

	invRows := [][]any{
		{"SKU", "Item Name", "Opening Milli", "Purchased Milli", "Sold Milli", "Adjusted Milli", "Closing Milli", "Closing Value (Paise)"},
	}
	for _, it := range snap.InventorySnapshot {
		invRows = append(invRows, []any{
			it.SKU, it.Name, it.OpeningMilli, it.PurchasedInMilli, it.SoldOutMilli, it.AdjustedMilli, it.ClosingMilli, it.ClosingValuePaise,
		})
	}

	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
			`<Override PartName="/xl/worksheets/sheet2.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
			`</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
			`</Relationships>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<sheets><sheet name="Summary" sheetId="1" r:id="rId1"/><sheet name="Inventory" sheetId="2" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet2.xml"/>` +
			`</Relationships>`,
		"xl/worksheets/sheet1.xml": buildWorksheetXML(summaryRows),
		"xl/worksheets/sheet2.xml": buildWorksheetXML(invRows),
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write([]byte(content)); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
