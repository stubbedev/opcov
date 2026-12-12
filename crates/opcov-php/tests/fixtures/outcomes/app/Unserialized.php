<?php

namespace App;

final class Unserialized
{
    public function restored(string $data): void
    {
        /** @var CleanType $type */
        $type = unserialize($data);
        echo $type?->value;
    }

    /**
     * @param list<string> $rows
     */
    public function restoredEach(array $rows): void
    {
        /** @var list<CleanType> $types */
        $types = array_map('unserialize', $rows);
        foreach ($types as $type) {
            echo $type?->value;
        }
    }
}
