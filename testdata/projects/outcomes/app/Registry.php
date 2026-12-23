<?php

namespace App;

use Acme\Kit\Repo;

/**
 * @extends Repo<CleanType>
 */
final class Registry extends Repo
{
    public function found(int $id): void
    {
        echo $this->find($id)?->value;
    }
}
