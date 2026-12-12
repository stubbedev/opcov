<?php

namespace App;

use Acme\Kit\Bag;

final class Leaks
{
    private const LABELS = ['a' => 'A'];

    /** @var CleanType */
    private $kind;

    private CleanType $native = CleanType::ADMIN;

    /**
     * @param array<string, CleanType> $map
     */
    public function remember(array $map, string $key): void
    {
        $this->kind = $map[$key];
        $this->native = $map[$key];
    }

    public function documentedProperty(): string
    {
        return $this->kind?->value;
    }

    public function nativeProperty(): string
    {
        return $this->native?->value;
    }

    /**
     * @param CleanType $type
     */
    public function documentedParameter($type): string
    {
        return $type?->value;
    }

    /**
     * @param CleanType $type
     */
    public function nullableParameter(?CleanType $type): string
    {
        return $type?->value;
    }

    public function nativeParameter(CleanType $type): string
    {
        return $type?->value;
    }

    public function extracted(CleanType $type, array $variables): string
    {
        extract($variables);

        return $type?->value;
    }

    public function renamed(CleanType $type, array $variables, string $name): string
    {
        $$name = $variables['type'];

        return $type?->value;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function returnedLookup(array $map, string $key): string
    {
        return $this->find($map, $key)?->value;
    }

    /**
     * @param array<string, CleanType> $map
     * @return CleanType
     */
    private function find(array $map, string $key)
    {
        return $map[$key];
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function mappedLookups(array $map, array $keys): CleanType
    {
        if ($keys === []) {
            return CleanType::ADMIN;
        }
        $found = array_map(fn ($key) => $map[$key], $keys);
        foreach ($found as $element) {
            return $element ?? CleanType::ADMIN;
        }

        return CleanType::ADMIN;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function writtenThroughReference(array $map, string $key): string
    {
        $kind = CleanType::ADMIN;
        $this->fill($map, $key, $kind);

        return $kind?->value;
    }

    public function rewrittenThroughReference(CleanType $kind): string
    {
        $this->reset($kind);

        return $kind?->value;
    }

    public function passedByValue(CleanType $kind): string
    {
        $this->describe($kind);

        return $kind?->value;
    }

    public function calledBack(CleanType $kind, callable $callback): string
    {
        $callback($kind);

        return $kind?->value;
    }

    /**
     * @param array<string, CleanType> $map
     */
    private function fill(array $map, string $key, CleanType &$out): void
    {
        $out = $map[$key];
    }

    private function reset(CleanType &$out): void
    {
        $out = CleanType::ADMIN;
    }

    private function describe(CleanType $kind): string
    {
        return $kind->value;
    }

    /**
     * @param array<string, string> $labels
     */
    public function reducedLookups(array $labels): string
    {
        return (new Bag(['a', 'b']))->map(fn ($key) => $labels[$key])->reduce(fn ($carry, $label) => $label, '') ?? 'none';
    }

    public function reducedCallable(): string
    {
        return (new Bag(['a', 'b']))->map($this->labelOf(...))->reduce(fn ($carry, $label) => $label, '') ?? 'none';
    }

    /**
     * @param array<string, string> $labels
     */
    public function foldedLookups(array $labels): string
    {
        return (new Bag(['a', 'b']))->map(fn ($key) => $labels[$key])->fold(fn ($carry, $label) => $label, '') ?? 'none';
    }

    public function vendorLabel(string $key): string
    {
        return (new Bag(['a', 'b']))->label($key) ?? 'none';
    }

    /**
     * @return string
     */
    private function labelOf(string $key)
    {
        return self::LABELS[$key];
    }

    /**
     * @return CleanType
     */
    private static function pick()
    {
        return CleanType::ADMIN;
    }

    public function anonymous(): object
    {
        return new class {
            public string $nativeLabel = '';

            public string $hintedLabel = '';

            public ?string $documentedLabel = null;

            public ?string $untypedLabel = null;

            public CleanType $native = CleanType::ADMIN {
                set {
                    $this->nativeLabel = $value?->value;
                    $this->native = $value;
                }
            }

            public CleanType $hinted = CleanType::ADMIN {
                set(CleanType $value) {
                    $this->hintedLabel = $value?->value;
                    $this->hinted = $value;
                }
            }

            /** @var CleanType */
            public $documented = CleanType::ADMIN {
                set {
                    $this->documentedLabel = $value?->value;
                    $this->documented = $value;
                }
            }

            /** @var CleanType */
            public $untyped = CleanType::ADMIN {
                set($value) {
                    $this->untypedLabel = $value?->value;
                    $this->untyped = $value;
                }
            }

            public static function pick(): CleanType
            {
                return CleanType::ADMIN;
            }

            public function anonymousStatic(): string
            {
                return self::pick()?->value;
            }

            public function anonymousNative(CleanType $type): string
            {
                return $type?->value;
            }

            /**
             * @param CleanType $type
             */
            public function anonymousDocumented($type): string
            {
                return $type?->value;
            }
        };
    }
}
