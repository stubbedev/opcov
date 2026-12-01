<?php

namespace Illuminate\Contracts\Queue;

interface PreparesForDispatch
{
    public function prepareForDispatch(): ?bool;
}
