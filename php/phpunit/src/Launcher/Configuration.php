<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Launcher;

use DOMDocument;
use DOMElement;
use InvalidArgumentException;
use OpCov\PHPUnit\Extension;
use OpCov\PHPUnit\Settings;

final readonly class Configuration
{
    private function __construct(
        public string $file,
        private DOMElement $root,
    ) {}

    public static function load(string $file): self
    {
        $document = new DOMDocument();
        $previous = libxml_use_internal_errors(true);

        try {
            $loaded = $document->load($file, LIBXML_NONET);
            $errors = libxml_get_errors();
            libxml_clear_errors();
        } finally {
            libxml_use_internal_errors($previous);
        }

        $root = $document->documentElement;

        if (!$loaded || $root === null) {
            throw new InvalidArgumentException(sprintf(
                'cannot parse the PHPUnit configuration %s: %s',
                $file,
                $errors === [] ? 'no document element' : trim($errors[0]->message),
            ));
        }

        return new self($file, $root);
    }

    /**
     * @return list<DOMElement>
     */
    public function sections(string $name): array
    {
        return $this->root->tagName === 'phpunit' ? self::children($this->root, $name) : [];
    }

    public function recordsPaths(): bool
    {
        foreach ($this->parameters() as $parameter) {
            if ($parameter->getAttribute('name') === Settings::PATH_COVERAGE) {
                return Settings::boolean(Settings::PATH_COVERAGE, $parameter->getAttribute('value'));
            }
        }

        return false;
    }

    /**
     * @return list<DOMElement>
     */
    private function parameters(): array
    {
        $parameters = [];

        foreach ($this->sections('extensions') as $extensions) {
            foreach (self::children($extensions, 'bootstrap') as $bootstrap) {
                if (ltrim($bootstrap->getAttribute('class'), characters: '\\') !== Extension::class) {
                    continue;
                }

                $parameters = [...$parameters, ...self::children($bootstrap, 'parameter')];
            }
        }

        return $parameters;
    }

    /**
     * @return list<DOMElement>
     */
    public static function children(DOMElement $parent, string ...$names): array
    {
        $children = [];

        foreach ($parent->childNodes as $child) {
            if (!$child instanceof DOMElement || !in_array($child->tagName, $names, strict: true)) {
                continue;
            }

            $children[] = $child;
        }

        return $children;
    }
}
