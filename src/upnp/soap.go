package upnp

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
)

type argument struct {
	name  string
	value string
}

// buildSOAPBody builds the SOAP envelope. serviceType is gateway-supplied,
// so it is XML-escaped like argument values before entering the attribute.
func (m *Mapping) buildSOAPBody(action string, args []argument) []byte {
	var escapedType bytes.Buffer
	xml.EscapeText(&escapedType, []byte(m.serviceType))
	var body bytes.Buffer
	body.WriteString(`<?xml version="1.0"?>`)
	body.WriteString(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" `)
	body.WriteString(`s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">`)
	body.WriteString(`<s:Body><u:` + action + ` xmlns:u="` + escapedType.String() + `">`)
	for _, arg := range args {
		body.WriteString("<" + arg.name + ">")
		xml.EscapeText(&body, []byte(arg.value))
		body.WriteString("</" + arg.name + ">")
	}
	body.WriteString("</u:" + action + "></s:Body></s:Envelope>")
	return body.Bytes()
}

// doSoapRequest sends one SOAP request and returns its body and status.
func (m *Mapping) doSoapRequest(req *http.Request) ([]byte, int, error) {
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	response, err := readLimited(resp.Body, maxDescription)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return response, resp.StatusCode, nil
}

// soap sends a SOAP request to the UPnP gateway and returns the response body.
func (m *Mapping) soap(action string, args []argument) ([]byte, error) {
	req, err := http.NewRequest(http.MethodPost, m.controlURL.String(),
		bytes.NewReader(m.buildSOAPBody(action, args)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+m.serviceType+"#"+action+`"`)
	response, status, err := m.doSoapRequest(req)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, soapStatusError(action, status, response)
	}
	return response, nil
}

// soapStatusError includes the gateway's SOAP fault text when present.
func soapStatusError(action string, status int, body []byte) error {
	fault := elementText(body, "faultstring")
	if fault == "" {
		fault = elementText(body, "errorCode")
	}
	if fault != "" {
		return fmt.Errorf("UPnP SOAP %s status %d: %s", action, status, fault)
	}
	return fmt.Errorf("UPnP SOAP %s status %d", action, status)
}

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
