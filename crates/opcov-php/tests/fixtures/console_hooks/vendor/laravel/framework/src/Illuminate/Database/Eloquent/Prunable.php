<?php

namespace Illuminate\Database\Eloquent;

trait Prunable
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

    public function prune()
    {
        $this->pruning();

        return $this->delete();
    }

    protected function pruning()
    {
    }
}
