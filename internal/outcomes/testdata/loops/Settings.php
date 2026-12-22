<?php

namespace App\Loops;

final class Settings
{
    /** @param list<string> $entries */
    public function __construct(private array $entries)
    {
    }

    /** @return non-empty-list<string>|null */
    public function mappings(): ?array
    {
        return $this->entries === [] ? null : $this->entries;
    }

    /** @return list<string>|null */
    public function list(): ?array
    {
        return $this->entries;
    }
}
