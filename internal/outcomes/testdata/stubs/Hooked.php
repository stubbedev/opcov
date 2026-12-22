<?php

namespace App\Overlaid;

use App\Models\File;
use Illuminate\Support\Collection;

/** @property int $magic */
final class Hooked
{
    /** @var Collection<int, File> */
    private Collection $rows;

    public int $read {
        get {
            $this->rows->pop();

            return 1;
        }
    }

    public int $written = 0 {
        set {
            $this->rows->pop();
            $this->written = $value;
        }
    }

    public int $plain = 0;

    /** @param Collection<int, File> $rows */
    public function __construct(Collection $rows)
    {
        $this->rows = $rows;
    }

    public function __get(string $name): int
    {
        $this->rows->pop();

        return 1;
    }

    /** @return Collection<int, File> */
    public function get(): Collection
    {
        return $this->rows;
    }
}
