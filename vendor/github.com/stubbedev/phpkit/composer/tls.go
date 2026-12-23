package composer

import (
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"
)

const (
	trustedCertificatePattern = `(?m)^(-+(?:BEGIN|END))[\t\n\v\f\r ]+TRUSTED[\t\n\v\f\r ]+(CERTIFICATE-+)$`
	trustedCertificateLabel   = "$1 $2"
	pemCertificate            = "CERTIFICATE"
	pemX509Certificate        = "X509 CERTIFICATE"
)

var trustedCertificate = lazyRegexp(trustedCertificatePattern)

type derElement struct {
	class    int
	tag      int
	compound bool
	optional bool
}

var (
	derSequence  = derElement{class: asn1.ClassUniversal, tag: asn1.TagSequence, compound: true}
	x509Shape    = []derElement{derSequence, derSequence, {class: asn1.ClassUniversal, tag: asn1.TagBitString}}
	x509TBSShape = []derElement{
		{class: asn1.ClassContextSpecific, tag: 0, compound: true, optional: true},
		{class: asn1.ClassUniversal, tag: asn1.TagInteger},
		derSequence, derSequence, derSequence, derSequence, derSequence,
		{class: asn1.ClassContextSpecific, tag: 1, optional: true},
		{class: asn1.ClassContextSpecific, tag: 2, optional: true},
		{class: asn1.ClassContextSpecific, tag: 3, compound: true, optional: true},
	}
)

func (l *locator) checkTLS() error {
	cafile, err := l.setting(keyCafile)
	if err != nil {
		return err
	}
	capath, err := l.setting(keyCapath)
	if err != nil {
		return err
	}
	if cafile != token.TextNone {
		if l.cafile, err = l.paths.resolve(l.dir, cafile); err != nil {
			return err
		}
		if err := checkCAFile(l.host.FS, l.cafile); err != nil {
			return err
		}
	}
	if capath == token.TextNone {
		return nil
	}
	if l.capath, err = l.paths.resolve(l.dir, capath); err != nil {
		return err
	}
	return checkCAPath(l.host.FS, l.capath)
}

func checkCAFile(fsys fs.FS, name string) error {
	data, found, err := readIfFile(fsys, name)
	switch {
	case err != nil:
		return fmt.Errorf(errCAFile, keyCafile, err, ErrEnvironment)
	case !found:
		return fmt.Errorf(errCAFile, keyCafile, fmt.Errorf(errInFile, name, errNotReadable), ErrEnvironment)
	case !holdsCertificate(trustedCertificate().ReplaceAll(data, []byte(trustedCertificateLabel))):
		return fmt.Errorf(errCAFile, keyCafile, fmt.Errorf(errInFile, name, errNotCertificate), ErrEnvironment)
	}
	return nil
}

func checkCAPath(fsys fs.FS, name string) error {
	f, err := fsys.Open(hostfs.Name(name))
	if err != nil {
		return fmt.Errorf(errCAFile, keyCapath, hostfs.ReadError(name, err), ErrEnvironment)
	}
	info, err := f.Stat()
	err = errors.Join(err, f.Close())
	switch {
	case err != nil:
		return fmt.Errorf(errCAFile, keyCapath, hostfs.ReadError(name, err), ErrEnvironment)
	case !info.IsDir():
		return fmt.Errorf(errCAFile, keyCapath, fmt.Errorf(errInFile, name, errNotDirectory), ErrEnvironment)
	}
	return nil
}

func holdsCertificate(data []byte) bool {
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		if block.Type == pemCertificate || block.Type == pemX509Certificate {
			return isX509(block.Bytes)
		}
	}
	return false
}

func isX509(der []byte) bool {
	var cert asn1.RawValue
	if _, err := asn1.Unmarshal(der, &cert); err != nil || !derSequence.matches(cert) {
		return false
	}
	parts, ok := derElements(cert.Bytes, x509Shape)
	if !ok {
		return false
	}
	_, ok = derElements(parts[0].Bytes, x509TBSShape)
	return ok
}

func (e derElement) matches(v asn1.RawValue) bool {
	return v.Class == e.class && v.Tag == e.tag && v.IsCompound == e.compound
}

func derElements(content []byte, shape []derElement) ([]asn1.RawValue, bool) {
	values := make([]asn1.RawValue, 0, len(shape))
	for _, e := range shape {
		var v asn1.RawValue
		if len(content) == 0 {
			if e.optional {
				continue
			}
			return nil, false
		}
		rest, err := asn1.Unmarshal(content, &v)
		switch {
		case err != nil:
			return nil, false
		case e.matches(v):
			values = append(values, v)
			content = rest
		case !e.optional:
			return nil, false
		}
	}
	return values, len(content) == 0
}
