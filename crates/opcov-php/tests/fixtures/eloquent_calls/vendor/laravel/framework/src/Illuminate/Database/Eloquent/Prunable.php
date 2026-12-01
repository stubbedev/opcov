<?php

namespace Illuminate\Database\Eloquent;

trait Prunable
{
    public function pruneAll(int $chunkSize = 1000)
    {
        return 0;
    }

    /** @return Builder<static> */
    public function prunable()
    {
        throw new \LogicException();
    }

    public function prune()
    {
        $this->pruning();
    }

    protected function pruning()
    {
    }
}
