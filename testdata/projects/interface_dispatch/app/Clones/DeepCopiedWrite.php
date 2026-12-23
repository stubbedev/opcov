<?php

namespace App\Clones;

final class DeepCopiedWrite
{
    public function __construct(private readonly Disk $drive)
    {
    }

    public function __clone()
    {
        foreach (get_object_vars($this) as $name => $value) {
            $this->$name = clone $value;
        }
    }

    public function handle(): ?string
    {
        return $this->drive->write('deep');
    }
}
