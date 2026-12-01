<?php

namespace App\Http\Requests;

use Illuminate\Foundation\Http\FormRequest;

final class HostRequest extends FormRequest
{
    public function rules(): array
    {
        return ['id' => $this->clienthost->id];
    }
}
