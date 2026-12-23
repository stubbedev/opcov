<?php

namespace App;

final class Presence
{
    private int $count = 0;

    /** @param array{id: int} $row */
    public function documentedMissing(array $row): bool
    {
        if (isset($row['name'])) {
            return true;
        }
        return !empty($row['name']);
    }

    /** @param int $id */
    public function documentedValue($id): bool
    {
        if (isset($id)) {
            return true;
        }
        return false;
    }

    public function certain(int $id): bool
    {
        $row = ['id' => $id];
        if (isset($row['name'])) {
            return false;
        }
        if (empty($row['label'])) {
            return true;
        }
        return false;
    }

    public function certainValue(int $id): bool
    {
        if (isset($id)) {
            return true;
        }
        return false;
    }

    public function certainProperty(): bool
    {
        if (isset($this->count)) {
            return true;
        }
        return false;
    }

    public function sometimes(int $id): ?string
    {
        if ($id > 1) {
            $name = 'n' . $id;
        }
        if ($name) {
            return 'named';
        }
        return $name ?? null;
    }

    public static function rebound(): \Closure
    {
        return function (): bool {
            if (isset($this)) {
                return true;
            }
            return false;
        };
    }

    /** @param non-empty-list<string> $names */
    public function counted(array $names, array $others): bool
    {
        if (count($names) === 0) {
            return false;
        }
        if (count($others) === 0) {
            return false;
        }
        return true;
    }

    /** @param list<string>|null $names */
    public function defaulted(?array $names): bool
    {
        foreach ($names ?? [] as $name) {
            if (is_string($name)) {
                return true;
            }
        }
        return false;
    }

    /** @param string $text */
    public function exploded($text, string $separator): bool
    {
        $pieces = explode('_', $text);
        if (!$pieces) {
            return false;
        }
        $parts = explode($separator, $text);
        if (!$parts) {
            return false;
        }
        return true;
    }

    public function initialised(array $names): bool
    {
        if ($names === null) {
            return false;
        }
        return $names === [1];
    }

    /** @return \ArrayObject<int, string> */
    private function declared(): \ArrayObject
    {
        return new \ArrayObject([]);
    }

    /** @return \ArrayObject<int, string> */
    private function documented(): object
    {
        return new \stdClass();
    }

    public function returned(): bool
    {
        if (!$this->declared() instanceof \ArrayObject) {
            return false;
        }
        if (!$this->documented() instanceof \ArrayObject) {
            return false;
        }
        return true;
    }
}
