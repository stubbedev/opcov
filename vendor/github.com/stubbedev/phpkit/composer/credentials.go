package composer

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/stubbedev/phpkit/token"
)

const (
	fieldConsumerKey    = "consumer-key"
	fieldConsumerSecret = "consumer-secret"
	fieldToken          = "token"
	fieldUsername       = "username"
	fieldPassword       = "password"
	fieldLocalCert      = "local_cert"
	fieldLocalKey       = "local_pk"
	fieldPassphrase     = "passphrase"
	integerDomain       = "an integer key"
)

type credentials struct {
	named    map[string]json.RawMessage
	numbered []json.RawMessage
}

func (c credentials) size() int { return len(c.named) + len(c.numbered) }

func mergeCredentials(old any, raw json.RawMessage) (credentials, error) {
	entries, _, err := phpArrayEntries(raw)
	if err != nil {
		return credentials{}, err
	}
	prev, _ := old.(credentials)
	merged := credentials{named: make(map[string]json.RawMessage, len(prev.named)+len(entries)), numbered: slices.Clone(prev.numbered)}
	maps.Copy(merged.named, prev.named)
	for _, key := range slices.Sorted(maps.Keys(entries)) {
		if phpIntKey(key) {
			merged.numbered = append(merged.numbered, entries[key])
			continue
		}
		merged.named[key] = entries[key]
	}
	return merged, nil
}

type credentialUse uint8

const (
	credentialInvalid credentialUse = iota
	credentialSkipped
	credentialUsed
)

type credentialLoader struct {
	domains string
	use     func(json.RawMessage) credentialUse
}

var credentialLoaders = map[string]credentialLoader{
	keyBitbucketOAuth:    {use: fieldCredential(requiredString(fieldConsumerKey), nullableString(fieldConsumerSecret))},
	keyGithubOAuth:       {domains: keyGithubDomains, use: tokenCredential},
	keyGitlabOAuth:       {domains: keyGitlabDomains, use: tokenOr(fieldCredential(requiredString(fieldToken)))},
	keyGitlabToken:       {domains: keyGitlabDomains, use: tokenOr(fieldCredential(requiredString(fieldUsername), nullableString(fieldToken)))},
	keyForgejoToken:      {domains: keyForgejoDomains, use: fieldCredential(requiredString(fieldUsername), nullableString(fieldToken))},
	keyHTTPBasic:         {use: fieldCredential(requiredString(fieldUsername), nullableString(fieldPassword))},
	keyBearer:            {use: tokenCredential},
	keyCustomHeaders:     {use: headersCredential},
	keyClientCertificate: {use: certificateCredential},
}

func (l *locator) loadCredentials() error {
	for _, key := range credentialSettings {
		creds, ok := l.config[key].(credentials)
		if !ok || creds.size() == 0 {
			continue
		}
		loader := credentialLoaders[key]
		if loader.domains != token.TextNone {
			domains, err := l.get(loader.domains)
			if err != nil {
				return err
			}
			if _, array := domains.(phpArray); !array {
				return fmt.Errorf(errAuthDomains, loader.domains, key, ErrSetting)
			}
		}
		for _, domain := range slices.Sorted(maps.Keys(creds.named)) {
			if raw := creds.named[domain]; loader.use(raw) == credentialInvalid {
				return fmt.Errorf(errAuthEntry, key, raw, domain, ErrSetting)
			}
		}
		for _, raw := range creds.numbered {
			if loader.use(raw) != credentialSkipped {
				return fmt.Errorf(errAuthEntry, key, raw, integerDomain, ErrSetting)
			}
		}
	}
	return nil
}

type credentialField struct {
	name     string
	nullable bool
}

func requiredString(name string) credentialField { return credentialField{name: name} }

func nullableString(name string) credentialField { return credentialField{name: name, nullable: true} }

func fieldCredential(fields ...credentialField) func(json.RawMessage) credentialUse {
	return func(raw json.RawMessage) credentialUse {
		entries, array, err := phpArrayEntries(raw)
		if err != nil || !array {
			return credentialInvalid
		}
		for _, f := range fields {
			v, err := decodeField(entries, f.name)
			if _, s := v.(string); err != nil || !s && (!f.nullable || v != nil) {
				return credentialInvalid
			}
		}
		return credentialUsed
	}
}

func decodeField(entries map[string]json.RawMessage, name string) (any, error) {
	raw, ok := entries[name]
	if !ok {
		return nil, errMissingField
	}
	return decodePHP(raw)
}

func tokenCredential(raw json.RawMessage) credentialUse {
	if v, err := decodePHP(raw); err == nil {
		if _, s := v.(string); s {
			return credentialUsed
		}
	}
	return credentialInvalid
}

func tokenOr(fields func(json.RawMessage) credentialUse) func(json.RawMessage) credentialUse {
	return func(raw json.RawMessage) credentialUse {
		if v, err := decodePHP(raw); err == nil {
			if _, array := v.(phpArray); array {
				return fields(raw)
			}
		}
		return tokenCredential(raw)
	}
}

func headersCredential(raw json.RawMessage) credentialUse {
	v, err := decodePHP(raw)
	switch {
	case err != nil:
		return credentialInvalid
	case v == nil:
		return credentialSkipped
	}
	return credentialUsed
}

func certificateCredential(raw json.RawMessage) credentialUse {
	entries, array, err := phpArrayEntries(raw)
	switch {
	case err != nil:
		return credentialInvalid
	case !array:
		return credentialSkipped
	}
	for _, name := range []string{fieldLocalCert, fieldLocalKey, fieldPassphrase} {
		if v, err := decodeField(entries, name); err == nil {
			if _, nested := v.(phpArray); nested {
				return credentialInvalid
			}
		}
	}
	if v, err := decodeField(entries, fieldLocalCert); err != nil || v == nil {
		return credentialSkipped
	}
	return credentialUsed
}
