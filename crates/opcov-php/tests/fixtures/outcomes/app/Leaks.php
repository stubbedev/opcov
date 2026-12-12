<?php

namespace App;

final class Leaks
{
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
}
