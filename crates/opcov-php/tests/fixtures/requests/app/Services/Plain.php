<?php

namespace App\Services;

use App\Http\Requests\StoreUser;
use App\Http\Responses\Download;

class Plain
{
    public function handle(StoreUser $request): Download
    {
        return new Download();
    }

    public function anything()
    {
        return $this->unknown;
    }

    public function rules(): array
    {
        return ['flag' => 'present_flag'];
    }
}
