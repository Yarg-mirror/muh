package upnp

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type argument struct {
	name  string
	value string
}

// soap sends a SOAP request to the UPnP gateway and returns the response body.
func (m *Mapping) soap(action string, args []argument) ([]byte, error) {
	var body bytes.Buffer
	body.WriteString(`<?xml version="1.0"?>`)
	body.WriteString(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" `)
	body.WriteString(`s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">`)
	body.WriteString(`<s:Body><u:` + action + ` xmlns:u="` + m.serviceType + `">`)
	for _, arg := range args {
		body.WriteString("<" + arg.name + ">")
		xml.EscapeText(&body, []byte(arg.value))
		body.WriteString("</" + arg.name + ">")
	}
	body.WriteString("</u:" + action + "></s:Body></s:Envelope>")

	req, err := http.NewRequest(http.MethodPost, m.controlURL.String(),
		bytes.NewReader(body.Bytes()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+m.serviceType+"#"+action+`"`)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	response, err := io.ReadAll(io.LimitReader(resp.Body, maxDescription))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("UPnP SOAP %s status %d", action, resp.StatusCode)
	}
	return response, nil
}

// elementText extracts the text content of the first XML element with the given name.
func elementText(body []byte, name string) string {
	dec := xml.NewDecoder(bytes.NewReader(body))
	for {
		token, err := dec.Token()
		if err != nil {
			return ""
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != name {
			continue
		}
		var value string
		if err := dec.DecodeElement(&value, &start); err != nil {
			return ""
		}
		return strings.TrimSpace(value)
	}
}
