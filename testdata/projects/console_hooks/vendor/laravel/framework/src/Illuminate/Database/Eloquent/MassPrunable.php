<?php

namespace Illuminate\Database\Eloquent;

trait MassPrunable
{
    public function pruneAll(int $chunkSize = 1000)
    {
        $this->prunable();

        return 0;
    }

    public function prunable()
    {
        return $this->newQuery();
    }
}
