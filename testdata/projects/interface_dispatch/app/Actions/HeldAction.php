<?php

namespace App\Actions;

final class HeldAction extends BaseAction
{
    public function handle(array $item): void
    {
        $this->context->describe();
        $this->context->getStrategy()->buildDocument($item);
        $this->context->addDocument($item);
    }
}
