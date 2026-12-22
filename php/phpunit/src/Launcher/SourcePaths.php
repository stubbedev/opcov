<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Launcher;

use DOMElement;
use InvalidArgumentException;

final readonly class SourcePaths
{
    /**
     * @param non-empty-list<string> $include
     * @param list<string> $exclude
     */
    private function __construct(
        public array $include,
        public array $exclude,
    ) {}

    public static function fromConfiguration(Configuration $configuration): self
    {
        $file = $configuration->file;
        $sources = $configuration->sections('source');
        $base = dirname($file);
        $include = self::paths($sources, 'include', $base, $file);

        if ($include === []) {
            throw new InvalidArgumentException(sprintf(
                'the PHPUnit configuration %s has no <source><include> entry, so there is nothing to measure',
                $file,
            ));
        }

        return new self($include, self::paths($sources, 'exclude', $base, $file));
    }

    /**
     * @param list<DOMElement> $sources
     *
     * @return list<string>
     */
    private static function paths(array $sources, string $section, string $base, string $file): array
    {
        $paths = [];

        foreach ($sources as $source) {
            foreach (Configuration::children($source, $section) as $group) {
                foreach (Configuration::children(
                    $group,
                    EntryKind::Directory->value,
                    EntryKind::File->value,
                ) as $element) {
                    foreach (SourceEntry::fromElement($element, $section, $file)->resolve($base) as $path) {
                        $paths[$path] = true;
                    }
                }
            }
        }

        ksort($paths, SORT_STRING);

        return array_keys($paths);
    }
}
